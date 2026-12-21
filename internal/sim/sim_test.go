package sim

import (
	"math"
	"testing"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

func byName(res ScenarioResult, name string) UpdaterStats {
	for _, s := range res.Stats {
		if s.Updater == name {
			return s
		}
	}
	return UpdaterStats{}
}

func TestV2ConstitutionBenchmarks(t *testing.T) {
	// 1. Calibrated aleatoric null: Dual Gate stays well-behaved under stochastic noise.
	nullRes, err := RunScenario(&epistemev2pb.SimScenario{
		Id:              "calibrated_null",
		Title:           "Calibrated Aleatoric Null",
		Kind:            epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_CALIBRATED_NULL,
		Trials:          300,
		Steps:           20,
		Seed:            42,
		InitialPrior:    0.55,
		TrueOutcomeProb: 0.55,
	})
	if err != nil {
		t.Fatalf("null scenario: %v", err)
	}
	v2Null := byName(nullRes, "v2_constitution")
	if v2Null.AlarmRate > 0.25 {
		t.Fatalf("expected v2 false alarm rate <= 0.25, got %.3f", v2Null.AlarmRate)
	}

	// 2. Coordinated spoofing: v2 stays much better calibrated than naive_bayes.
	spoofRes, err := RunScenario(&epistemev2pb.SimScenario{
		Id:              "spoofing",
		Title:           "Coordinated Spoofing",
		Kind:            epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_COORDINATED_SPOOFING,
		Trials:          200,
		Steps:           15,
		Seed:            7,
		InitialPrior:    0.50,
		TrueOutcomeProb: 0.20,
		SourceAccuracy:  0.80,
		AdversaryBias:   0.92,
	})
	if err != nil {
		t.Fatalf("spoofing scenario: %v", err)
	}
	v2Spoof := byName(spoofRes, "v2_constitution")
	nbSpoof := byName(spoofRes, "naive_bayes")
	if v2Spoof.MeanBrier >= nbSpoof.MeanBrier {
		t.Fatalf("expected v2 Brier < naive_bayes Brier under spoofing: v2=%.4f nb=%.4f", v2Spoof.MeanBrier, nbSpoof.MeanBrier)
	}

	// 3. Costly signal against interest: v2 moves sharply downward, beating dogmatic.
	costlyRes, err := RunScenario(&epistemev2pb.SimScenario{
		Id:              "costly",
		Title:           "Costly Signal Against Interest",
		Kind:            epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_COSTLY_SIGNAL,
		Trials:          200,
		Steps:           8,
		Seed:            99,
		InitialPrior:    0.80,
		TrueOutcomeProb: 0.10,
		SourceAccuracy:  0.85,
		AdversaryBias:   0.90,
	})
	if err != nil {
		t.Fatalf("costly scenario: %v", err)
	}
	v2Costly := byName(costlyRes, "v2_constitution")
	dogCostly := byName(costlyRes, "dogmatic")
	if v2Costly.FinalMeanPred >= 0.25 {
		t.Fatalf("expected v2 final mean prediction < 0.25 on costly signals, got %.4f", v2Costly.FinalMeanPred)
	}
	if v2Costly.MeanBrier >= dogCostly.MeanBrier {
		t.Fatalf("expected v2 Brier < dogmatic Brier on costly signals: v2=%.4f dog=%.4f", v2Costly.MeanBrier, dogCostly.MeanBrier)
	}

	// 4. Heavy-tailed unexplained anomalies: v2 pulls forecast toward 0.50 and triggers review.
	anomRes, err := RunScenario(&epistemev2pb.SimScenario{
		Id:              "anomalies",
		Title:           "Heavy-Tailed Unexplained Anomalies",
		Kind:            epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_HEAVY_TAILED_ANOMALIES,
		Trials:          200,
		Steps:           12,
		Seed:            123,
		InitialPrior:    0.75,
		TrueOutcomeProb: 0.50,
		AnomalySurprise: 0.92,
		GlitchFloor:     0.05,
	})
	if err != nil {
		t.Fatalf("anomaly scenario: %v", err)
	}
	v2Anom := byName(anomRes, "v2_constitution")
	nbAnom := byName(anomRes, "naive_bayes")
	if math.Abs(v2Anom.FinalMeanPred-0.50) >= 0.10 {
		t.Fatalf("expected v2 to stay within 0.10 of 0.50 on repeated anomalies, got %.4f", v2Anom.FinalMeanPred)
	}
	if v2Anom.MeanBrier >= nbAnom.MeanBrier {
		t.Fatalf("expected v2 Brier < naive_bayes Brier on repeated anomalies: v2=%.4f nb=%.4f", v2Anom.MeanBrier, nbAnom.MeanBrier)
	}
	if v2Anom.AlarmRate < 0.95 {
		t.Fatalf("expected v2 to detect repeated anomalies via unknown mass: got %.3f", v2Anom.AlarmRate)
	}

	// 5. Regime shift: v2 beats dogmatic on Brier and naive_bayes on log-loss after mid-stream flip.
	shiftRes, err := RunScenario(&epistemev2pb.SimScenario{
		Id:                   "regime_shift",
		Title:                "Mid-Stream Regime Shift",
		Kind:                 epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_REGIME_SHIFT,
		Trials:               200,
		Steps:                30,
		Seed:                 2026,
		InitialPrior:         0.80,
		TrueOutcomeProb:      0.85,
		ShiftStep:            10,
		PostShiftOutcomeProb: 0.15,
		SourceAccuracy:       0.80,
		RevisionCost:         1.5,
	})
	if err != nil {
		t.Fatalf("regime shift scenario: %v", err)
	}
	v2Shift := byName(shiftRes, "v2_constitution")
	nbShift := byName(shiftRes, "naive_bayes")
	dogShift := byName(shiftRes, "dogmatic")
	if v2Shift.MeanBrier >= dogShift.MeanBrier {
		t.Fatalf("expected v2 Brier < dogmatic Brier on regime shift: v2=%.4f dog=%.4f", v2Shift.MeanBrier, dogShift.MeanBrier)
	}
	if v2Shift.MeanLogLoss >= nbShift.MeanLogLoss {
		t.Fatalf("expected v2 LogLoss < naive_bayes LogLoss on regime shift: v2=%.4f nb=%.4f", v2Shift.MeanLogLoss, nbShift.MeanLogLoss)
	}
}
