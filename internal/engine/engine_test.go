package engine

import (
	"math"
	"testing"
	"time"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

func sumProbs(probs map[string]float64) float64 {
	s := 0.0
	for _, v := range probs {
		s += v
	}
	return s
}

func TestSimplexInvariantAndCromwellClamp(t *testing.T) {
	spec, err := DefaultBinaryBeliefSpec("solvency", "Counterparty solvent", "missed_settlement", 0.70, 0.05)
	if err != nil {
		t.Fatalf("DefaultBinaryBeliefSpec: %v", err)
	}
	b, err := NewBeliefState(spec)
	if err != nil {
		t.Fatalf("NewBeliefState: %v", err)
	}

	for i := 0; i < 20; i++ {
		_, err := b.ApplyChannel(&epistemev2pb.SignalChannel{
			Source: "audit",
			Channel: &epistemev2pb.SignalChannel_Direct{
				Direct: &epistemev2pb.DirectSignal{
					TargetHypothesisId: "true",
					LogLikelihoodRatio: 5.0,
				},
			},
		})
		if err != nil {
			t.Fatalf("ApplyChannel iter %d: %v", i, err)
		}
	}

	if got := sumProbs(b.Probs); math.Abs(got-1.0) > 1e-12 {
		t.Fatalf("probabilities must sum to 1, got %.15f", got)
	}
	for id, p := range b.Probs {
		if p < spec.Epsilon-1e-15 {
			t.Fatalf("hypothesis %q violated Cromwell floor: got %g < %g", id, p, spec.Epsilon)
		}
	}
}

func TestBiasedSourceDiscountsSelfServingAndPreservesCostlySignal(t *testing.T) {
	spec, _ := DefaultBinaryBeliefSpec("solvency", "Counterparty solvent", "default", 0.50, 0.05)

	// Self-serving claim with bias 0.99 barely moves belief.
	bSelf, _ := NewBeliefState(spec)
	beforeSelf := bSelf.Probs["true"]
	if _, err := bSelf.ApplyChannel(&epistemev2pb.SignalChannel{
		Source: "counterparty_pr",
		Channel: &epistemev2pb.SignalChannel_BiasedSource{
			BiasedSource: &epistemev2pb.BiasedSourceSignal{
				ReportedHypothesisId:  "true",
				PreferredHypothesisId: "true",
				BaseAccuracy:          0.85,
				BiasRate:              0.99,
			},
		},
	}); err != nil {
		t.Fatalf("self-serving ApplyChannel: %v", err)
	}
	deltaSelf := math.Abs(bSelf.Probs["true"] - beforeSelf)
	if deltaSelf > 0.01 {
		t.Fatalf("self-serving signal at a=0.99 moved probability too far: delta=%.4f", deltaSelf)
	}

	// Costly admission against interest with bias 0.99 keeps full diagnostic LR.
	bCostly, _ := NewBeliefState(spec)
	beforeCostly := bCostly.Probs["false"]
	if _, err := bCostly.ApplyChannel(&epistemev2pb.SignalChannel{
		Source: "counterparty_pr",
		Channel: &epistemev2pb.SignalChannel_BiasedSource{
			BiasedSource: &epistemev2pb.BiasedSourceSignal{
				ReportedHypothesisId:  "false",
				PreferredHypothesisId: "true",
				BaseAccuracy:          0.85,
				BiasRate:              0.99,
			},
		},
	}); err != nil {
		t.Fatalf("costly ApplyChannel: %v", err)
	}
	deltaCostly := bCostly.Probs["false"] - beforeCostly
	if deltaCostly < 0.25 {
		t.Fatalf("costly signal against interest should shift decisively, got delta=%.4f (before=%.4f after=%.4f)",
			deltaCostly, beforeCostly, bCostly.Probs["false"])
	}
}

func TestNoisyAnomaliesRouteMassToUnknown(t *testing.T) {
	spec, _ := DefaultBinaryBeliefSpec("sensor", "Sensor accurate", "drift", 0.70, 0.05)
	b, _ := NewBeliefState(spec)

	anomaly := &epistemev2pb.SignalChannel{
		Source: "telemetry",
		Channel: &epistemev2pb.SignalChannel_NoisyAnomaly{
			NoisyAnomaly: &epistemev2pb.NoisyAnomalySignal{
				Surprise:    0.95,
				GlitchFloor: 0.05,
			},
		},
	}

	// A single unexplained glitch does not destroy the belief.
	if _, err := b.ApplyChannel(anomaly); err != nil {
		t.Fatalf("single anomaly: %v", err)
	}
	if b.UnknownMass() > 0.25 {
		t.Fatalf("single anomaly shifted too much mass to unknown: %.4f", b.UnknownMass())
	}

	// Five total unexplained anomalies push unknown mass above threshold (0.30).
	for i := 0; i < 4; i++ {
		if _, err := b.ApplyChannel(anomaly); err != nil {
			t.Fatalf("anomaly %d: %v", i+2, err)
		}
	}
	if !b.UnknownThresholdExceeded() {
		t.Fatalf("repeated anomalies should exceed unknown threshold 0.30, got %.4f", b.UnknownMass())
	}
}

func TestCalibrationDualGateNoFalseAlarmOnFairCoinAndCatchesOverconfidence(t *testing.T) {
	cfg := DefaultCalibrationConfig()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// Perfectly calibrated alternating fair-coin sequence at p=0.5.
	var fair []ResolvedForecast
	for i := 0; i < 20; i++ {
		y := i % 2
		fair = append(fair, ResolvedForecast{
			PredictionID: "p",
			PBefore:      0.50,
			Outcome:      y,
			Brier:        BrierScore(0.50, y),
			LogLoss:      LogLossScore(0.50, y),
			ResolvedAt:   now,
		})
	}
	fairRep := EvaluateCalibration(fair, cfg, 0.05)
	if fairRep.ReviewTriggered {
		t.Fatalf("calibrated p=0.5 sequence falsely triggered review: %+v", fairRep)
	}

	// Overconfident sequence predicting 0.95 while hitting 0 half the time.
	var over []ResolvedForecast
	for i := 0; i < 12; i++ {
		y := 1
		if i%2 == 0 {
			y = 0
		}
		over = append(over, ResolvedForecast{
			PredictionID: "o",
			PBefore:      0.95,
			Outcome:      y,
			Brier:        BrierScore(0.95, y),
			LogLoss:      LogLossScore(0.95, y),
			ResolvedAt:   now,
		})
	}
	overRep := EvaluateCalibration(over, cfg, 0.05)
	if !overRep.ReviewTriggered {
		t.Fatalf("overconfident sequence should trigger Dual Gate review: %+v", overRep)
	}
}

func TestDecoupledActionPolicyHysteresis(t *testing.T) {
	spec, _ := DefaultBinaryBeliefSpec("vendor", "Vendor reliable", "outage", 0.60, 0.05)
	spec.ActionPolicy = &epistemev2pb.ActionPolicy{
		CurrentActionId: "keep",
		SwitchingCost:   0.50,
		Actions: []*epistemev2pb.ActionPayoff{
			{
				ActionId: "keep",
				Label:    "Keep Vendor",
				UtilityByHypothesis: map[string]float64{
					"true":    1.0,
					"false":   -2.0,
					"unknown": -0.5,
				},
			},
			{
				ActionId: "migrate",
				Label:    "Migrate Vendor",
				UtilityByHypothesis: map[string]float64{
					"true":    0.0,
					"false":   0.0,
					"unknown": 0.0,
				},
			},
		},
	}

	b, err := NewBeliefState(spec)
	if err != nil {
		t.Fatalf("NewBeliefState: %v", err)
	}
	beforeP := b.Probs["true"]
	dec := EvaluateActionPolicy(b)
	if dec.ShouldSwitch {
		t.Fatalf("expected hold below switching cost, got %+v", dec)
	}
	if b.Probs["true"] != beforeP {
		t.Fatal("action policy evaluation mutated belief probability")
	}

	// Strong refuting signal drops EV(keep) far below -kappa, triggering switch.
	if _, err := b.ApplyChannel(&epistemev2pb.SignalChannel{
		Source: "sre",
		Channel: &epistemev2pb.SignalChannel_Direct{
			Direct: &epistemev2pb.DirectSignal{
				TargetHypothesisId: "false",
				LogLikelihoodRatio: 2.5,
			},
		},
	}); err != nil {
		t.Fatalf("ApplyChannel: %v", err)
	}
	dec2 := EvaluateActionPolicy(b)
	if !dec2.ShouldSwitch || dec2.BestActionID != "migrate" {
		t.Fatalf("expected switch to migrate after strong refutation, got %+v", dec2)
	}
}

func TestStrictCommitmentValidationAndAudit(t *testing.T) {
	spec, _ := DefaultBinaryBeliefSpec("solvency", "Counterparty solvent", "missed_settlement", 0.70, 0.05)
	b, _ := NewBeliefState(spec)
	b.LastEventSeq = 1
	beliefs := map[string]*BeliefState{"solvency": b}

	// Empty INSTRUMENTAL_RULE dependency must fail.
	badInst := &epistemev2pb.Commitment{
		Id:        "no_dep",
		Title:     "Bad rule",
		Statement: "Keep funds at counterparty.",
		Kind:      epistemev2pb.CommitmentKind_COMMITMENT_KIND_INSTRUMENTAL_RULE,
	}
	if err := ValidateCommitment(badInst, beliefs); err == nil {
		t.Fatal("expected error for INSTRUMENTAL_RULE without empirical dependency")
	}

	// TERMINAL_VALUE without counterexample_test must fail.
	badTerm := &epistemev2pb.Commitment{
		Id:                "no_test",
		Title:             "Bad terminal value",
		Statement:         "Follow fallibilism.",
		Kind:              epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE,
		ReviewCadenceDays: 30,
	}
	if err := ValidateCommitment(badTerm, beliefs); err == nil {
		t.Fatal("expected error for TERMINAL_VALUE without counterexample_test")
	}

	goodInst := &epistemev2pb.Commitment{
		Id:        "treasury_exposure",
		Title:     "Hold treasury at counterparty",
		Statement: "Keep settlement funds on counterparty rail while solvent.",
		Kind:      epistemev2pb.CommitmentKind_COMMITMENT_KIND_INSTRUMENTAL_RULE,
		Dependencies: []*epistemev2pb.EmpiricalDependency{
			{
				BeliefId:             "solvency",
				RequiredHypothesisId: "true",
				MinProbability:       0.75,
			},
		},
	}
	if err := ValidateCommitment(goodInst, beliefs); err != nil {
		t.Fatalf("unexpected error for valid INSTRUMENTAL_RULE: %v", err)
	}

	goodTerm := &epistemev2pb.Commitment{
		Id:                 "epistemic_honesty",
		Title:              "Epistemic honesty",
		Statement:          "Never alter M solely to flatter C.",
		Kind:               epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE,
		CounterexampleTest: "Construct a natural regime where hiding belief updates outperforms calibrated tracking on proper scoring rules.",
		ReviewCadenceDays:  30,
	}
	if err := ValidateCommitment(goodTerm, beliefs); err != nil {
		t.Fatalf("unexpected error for valid TERMINAL_VALUE: %v", err)
	}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	rep := RunAudit(beliefs, []*epistemev2pb.Commitment{goodInst, goodTerm}, nil, nil, now)
	if len(rep.OpenTensions) != 1 || rep.OpenTensions[0].CommitmentID != "treasury_exposure" {
		t.Fatalf("expected 1 open tension, got %+v", rep.OpenTensions)
	}
	if len(rep.OverdueAudits) != 1 || rep.OverdueAudits[0].CommitmentID != "epistemic_honesty" {
		t.Fatalf("expected 1 overdue terminal value audit, got %+v", rep.OverdueAudits)
	}

	// Resolving tension at seq >= LastEventSeq clears it until the next update.
	resolved := map[string]ResolvedTensionState{
		TensionKey("treasury_exposure", "solvency"): {
			EventSeq:  2,
			Timestamp: now,
		},
	}
	lastAudits := map[string]AuditEntry{
		"epistemic_honesty": {
			Timestamp: now,
			Record:    &epistemev2pb.AuditRecorded{CommitmentId: "epistemic_honesty", Passed: true},
		},
	}
	rep2 := RunAudit(beliefs, []*epistemev2pb.Commitment{goodInst, goodTerm}, resolved, lastAudits, now)
	if !rep2.Clean {
		t.Fatalf("expected clean audit after resolution and review, got %+v", rep2)
	}

	// Failed audit must keep OverdueAudits populated.
	failedAudits := map[string]AuditEntry{
		"epistemic_honesty": {
			Timestamp: now,
			Record:    &epistemev2pb.AuditRecorded{CommitmentId: "epistemic_honesty", Passed: false},
		},
	}
	repFail := RunAudit(beliefs, []*epistemev2pb.Commitment{goodInst, goodTerm}, resolved, failedAudits, now)
	if len(repFail.OverdueAudits) != 1 {
		t.Fatalf("expected failed audit to remain overdue, got %+v", repFail.OverdueAudits)
	}

	// Collision-free TensionKey.
	if TensionKey("a::b", "c") == TensionKey("a", "b::c") {
		t.Fatal("TensionKey collided on delimiter")
	}
}

func TestBiasedSourceK3NormalizedAndRejectsUnknown(t *testing.T) {
	spec := &epistemev2pb.BeliefSpec{
		Id:                    "tri",
		Title:                 "Three-way hypothesis",
		FalsificationCriteria: "test",
		Epsilon:               DefaultEpsilon,
		Hypotheses: []*epistemev2pb.Hypothesis{
			{Id: "h1", Label: "H1", Prior: 0.30, PredictiveProb: 0.9},
			{Id: "h2", Label: "H2", Prior: 0.30, PredictiveProb: 0.5},
			{Id: "h3", Label: "H3", Prior: 0.30, PredictiveProb: 0.1},
			{Id: "unknown", Label: "Unknown", Prior: 0.10, PredictiveProb: 0.5, IsUnknown: true},
		},
	}
	chSelf := &epistemev2pb.SignalChannel{
		Channel: &epistemev2pb.SignalChannel_BiasedSource{
			BiasedSource: &epistemev2pb.BiasedSourceSignal{
				ReportedHypothesisId:  "h1",
				PreferredHypothesisId: "h1",
				BaseAccuracy:          0.8,
				BiasRate:              0.5,
			},
		},
	}
	likes, err := EvaluateChannel(spec, chSelf)
	if err != nil {
		t.Fatalf("EvaluateChannel K=3: %v", err)
	}
	namedSum := likes["h1"] + likes["h2"] + likes["h3"]
	if math.Abs(namedSum-2.0) > 1e-12 {
		// r + a(1-r) + 2*(a + (1-a)(1-r)/2) = r + a - ar + 2a + 1 - a - r + ar = 1 + 2a = 2.0 at a=0.5.
		t.Fatalf("unexpected K=3 self-serving named sum: got %.12f want 2.0 (%+v)", namedSum, likes)
	}
	if math.Abs(likes["unknown"]-(0.5+0.5/3.0)) > 1e-12 {
		t.Fatalf("unexpected K=3 unknown likelihood: %v", likes["unknown"])
	}

	// Unknown cannot be reported or preferred.
	for _, pair := range [][2]string{{"unknown", "h1"}, {"h1", "unknown"}} {
		_, err := EvaluateChannel(spec, &epistemev2pb.SignalChannel{
			Channel: &epistemev2pb.SignalChannel_BiasedSource{
				BiasedSource: &epistemev2pb.BiasedSourceSignal{
					ReportedHypothesisId:  pair[0],
					PreferredHypothesisId: pair[1],
					BaseAccuracy:          0.8,
					BiasRate:              0.2,
				},
			},
		})
		if err == nil {
			t.Fatalf("expected error for unknown in biased source pair %v", pair)
		}
	}

	// Calibration config rejects NaN/Inf and clamps MinSamples <= RegretWindow.
	c := normalizeCalibrationConfig(&epistemev2pb.CalibrationConfig{
		ZThreshold:           math.NaN(),
		RegretWindow:         5,
		RegretMargin:         math.Inf(1),
		MinSamples:           12,
		UnknownMassThreshold: 1.5,
	})
	if c.ZThreshold != DefaultZThreshold || c.RegretMargin != DefaultRegretMargin || c.MinSamples != 5 || c.UnknownMassThreshold != DefaultUnknownMassThreshold {
		t.Fatalf("unexpected normalized calibration config: %+v", c)
	}
}
