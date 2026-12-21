package ledger

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuel-adekunle/episteme/internal/engine"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

func TestStoreRoundTripDeterminismAndValidation(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := store.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	spec, err := engine.DefaultBinaryBeliefSpec("solvency", "Counterparty solvent", "missed_settlement", 0.70, 0.05)
	if err != nil {
		t.Fatalf("DefaultBinaryBeliefSpec: %v", err)
	}
	baseTime := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	reg := &epistemev2pb.LedgerEvent{
		EventId:   "e1",
		Timestamp: baseTime.Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_BeliefRegistered{
			BeliefRegistered: &epistemev2pb.BeliefRegistered{Spec: spec},
		},
	}

	// Deterministic ProtoJSONL encoding check.
	first, err := MarshalEventJSONL(reg)
	if err != nil {
		t.Fatalf("MarshalEventJSONL: %v", err)
	}
	for i := 0; i < 20; i++ {
		again, err := MarshalEventJSONL(reg)
		if err != nil {
			t.Fatalf("MarshalEventJSONL iter %d: %v", i, err)
		}
		if !bytes.Equal(first, again) {
			t.Fatalf("ProtoJSONL encoding is non-deterministic:\n%s\n%s", first, again)
		}
	}

	if err := store.AppendEvent(reg); err != nil {
		t.Fatalf("AppendEvent reg: %v", err)
	}

	// Duplicate belief ID rejected.
	if err := store.AppendEvent(reg); err == nil {
		t.Fatal("expected error for duplicate belief registration")
	}

	// Pre-register prediction capturing p_before before subsequent signal.
	snap, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	pBefore := snap.Beliefs["solvency"].MarginalPredictiveProb()
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e2",
		Timestamp: baseTime.Add(time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_PredictionLogged{
			PredictionLogged: &epistemev2pb.PredictionLogged{
				PredictionId: "pred1",
				BeliefId:     "solvency",
				Statement:    "Q4 settlement arrives on time",
				PBefore:      pBefore,
				DueAt:        "2026-12-15",
			},
		},
	}); err != nil {
		t.Fatalf("AppendEvent predict: %v", err)
	}

	// Signal updates belief after prediction is logged (must NOT change p_before!).
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e3",
		Timestamp: baseTime.Add(2 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_SignalObserved{
			SignalObserved: &epistemev2pb.SignalObserved{
				BeliefId: "solvency",
				Signal: &epistemev2pb.SignalChannel{
					Source: "clearinghouse",
					Channel: &epistemev2pb.SignalChannel_Direct{
						Direct: &epistemev2pb.DirectSignal{
							TargetHypothesisId: "false",
							LogLikelihoodRatio: 2.0,
						},
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("AppendEvent signal: %v", err)
	}

	// Unspecified outcome rejected.
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e4_bad",
		Timestamp: baseTime.Add(3 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_OutcomeResolved{
			OutcomeResolved: &epistemev2pb.OutcomeResolved{
				PredictionId: "pred1",
				Outcome:      epistemev2pb.Outcome_OUTCOME_UNSPECIFIED,
			},
		},
	}); err == nil {
		t.Fatal("expected error for OUTCOME_UNSPECIFIED")
	}

	// Resolve prediction against immutable p_before.
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e4",
		Timestamp: baseTime.Add(3 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_OutcomeResolved{
			OutcomeResolved: &epistemev2pb.OutcomeResolved{
				PredictionId: "pred1",
				Outcome:      epistemev2pb.Outcome_OUTCOME_TRUE,
				Note:         "Settled on time",
			},
		},
	}); err != nil {
		t.Fatalf("AppendEvent resolve: %v", err)
	}

	// Double resolution rejected.
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e5_dup",
		Timestamp: baseTime.Add(4 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_OutcomeResolved{
			OutcomeResolved: &epistemev2pb.OutcomeResolved{
				PredictionId: "pred1",
				Outcome:      epistemev2pb.Outcome_OUTCOME_FALSE,
			},
		},
	}); err == nil {
		t.Fatal("expected error for double resolution")
	}

	// Save strict .textproto commitment.
	comm := &epistemev2pb.Commitment{
		Id:        "settlement_line",
		Title:     "Keep settlement line open",
		Statement: "Maintain active rail while counterparty solvency >= 0.70.",
		Kind:      epistemev2pb.CommitmentKind_COMMITMENT_KIND_INSTRUMENTAL_RULE,
		Dependencies: []*epistemev2pb.EmpiricalDependency{
			{
				BeliefId:             "solvency",
				RequiredHypothesisId: "true",
				MinProbability:       0.70,
			},
		},
	}
	if err := store.SaveCommitment(comm); err != nil {
		t.Fatalf("SaveCommitment: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.CommitmentsDir(), "settlement_line.textproto")); err != nil {
		t.Fatalf("expected .textproto file on disk: %v", err)
	}

	finalSnap, err := store.LoadAt(baseTime.Add(5 * time.Hour))
	if err != nil {
		t.Fatalf("final LoadAt: %v", err)
	}
	pred := finalSnap.Predictions["pred1"]
	if math.Abs(pred.PBefore-pBefore) > 1e-12 {
		t.Fatalf("p_before drifted: got %.6f want %.6f", pred.PBefore, pBefore)
	}
	wantBrier := engine.BrierScore(pBefore, 1)
	if math.Abs(pred.Brier-wantBrier) > 1e-12 {
		t.Fatalf("brier mismatch: got %.6f want %.6f", pred.Brier, wantBrier)
	}
	if len(finalSnap.AuditReport.OpenTensions) != 1 {
		t.Fatalf("expected 1 open tension after solvency dropped below 0.70, got %+v", finalSnap.AuditReport.OpenTensions)
	}

	// Duplicate event_id rejected.
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e1",
		Timestamp: baseTime.Add(6 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_AuditRecorded{
			AuditRecorded: &epistemev2pb.AuditRecorded{CommitmentId: "settlement_line", Passed: true},
		},
	}); err == nil {
		t.Fatal("expected duplicate event_id rejected")
	}

	// NaN p_before rejected.
	if err := store.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e_nan",
		Timestamp: baseTime.Add(6 * time.Hour).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_PredictionLogged{
			PredictionLogged: &epistemev2pb.PredictionLogged{
				PredictionId: "pred_nan",
				BeliefId:     "solvency",
				Statement:    "NaN check",
				PBefore:      math.NaN(),
			},
		},
	}); err == nil {
		t.Fatal("expected NaN p_before rejected")
	}

	// Unknown commitment rejected unconditionally even when CommitmentByID is empty.
	emptyStore := NewStore(t.TempDir())
	if err := emptyStore.Init(); err != nil {
		t.Fatal(err)
	}
	if err := emptyStore.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e_unk_comm",
		Timestamp: baseTime.Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_AuditRecorded{
			AuditRecorded: &epistemev2pb.AuditRecorded{CommitmentId: "nonexistent", Passed: true},
		},
	}); err == nil {
		t.Fatal("expected unknown commitment rejected in audit_recorded")
	}
}
