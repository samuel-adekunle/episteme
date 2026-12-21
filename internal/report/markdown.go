package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/samuel-adekunle/episteme/internal/engine"
	"github.com/samuel-adekunle/episteme/internal/ledger"
	"github.com/samuel-adekunle/episteme/internal/sim"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

// RenderLedgerMarkdown renders a Markdown summary of the ledger.
func RenderLedgerMarkdown(w io.Writer, snap *ledger.Snapshot) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Episteme v2 Ledger Summary\n\n")
	fmt.Fprintf(&b, "- **Generated:** %s\n", snap.AuditReport.GeneratedAt.Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(&b, "- **Events:** %d\n", snap.EventCount)
	fmt.Fprintf(&b, "- **Audit Clean:** %v\n\n", snap.AuditReport.Clean)

	b.WriteString("## Model Beliefs (M)\n\n")
	b.WriteString("| Belief | Distribution | P(Y=1) | Brier | Log-Loss | Bias Z | Status |\n")
	b.WriteString("| :--- | :--- | :--- | :--- | :--- | :--- | :--- |\n")
	for _, id := range snap.BeliefOrder {
		st := snap.Beliefs[id]
		var parts []string
		for _, h := range st.Order {
			parts = append(parts, fmt.Sprintf("%s=%.1f%%", h, st.Probs[h]*100))
		}
		cal := engine.EvaluateCalibration(st.History, st.Spec.CalibrationConfig, st.UnknownMass())
		status := "Calibrated"
		if cal.ReviewTriggered {
			status = "Review: " + strings.Join(cal.Reasons, ",")
		} else if st.UnknownThresholdExceeded() {
			status = "Unknown > threshold"
		}
		brierStr, llStr, zStr := "-", "-", "-"
		if cal.WindowCount > 0 {
			brierStr = fmt.Sprintf("%.4f", cal.MeanBrier)
			llStr = fmt.Sprintf("%.4f", cal.MeanLogLoss)
			zStr = fmt.Sprintf("%.3f", cal.BiasZScore)
		}
		fmt.Fprintf(&b, "| %s (`%s`) | %s | %.1f%% | %s | %s | %s | %s |\n",
			st.Spec.Title, id, strings.Join(parts, ", "), st.MarginalPredictiveProb()*100, brierStr, llStr, zStr, status)
	}

	b.WriteString("\n## Commitments (C)\n\n")
	b.WriteString("| Commitment | Kind | Anchor / Counterexample Test |\n")
	b.WriteString("| :--- | :--- | :--- |\n")
	for _, c := range snap.Commitments {
		kind := "INSTRUMENTAL_RULE"
		if c.Kind == epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE {
			kind = "TERMINAL_VALUE"
		}
		anchor := c.CounterexampleTest
		if len(c.Dependencies) > 0 {
			var ds []string
			for _, d := range c.Dependencies {
				ds = append(ds, fmt.Sprintf("%s[%s]>=%.0f%%", d.BeliefId, d.RequiredHypothesisId, d.MinProbability*100))
			}
			anchor = strings.Join(ds, "; ")
		}
		fmt.Fprintf(&b, "| %s (`%s`) | %s | %s |\n", c.Title, c.Id, kind, anchor)
	}

	if len(snap.AuditReport.OpenTensions) > 0 {
		b.WriteString("\n## Open Tensions\n\n")
		for _, t := range snap.AuditReport.OpenTensions {
			fmt.Fprintf(&b, "- `%s` vs `%s[%s]`: requires >= %.1f%%, live %.1f%%\n",
				t.CommitmentID, t.BeliefID, t.RequiredHypothesisID, t.MinProbability*100, t.CurrentProbability*100)
		}
	}

	if len(snap.AuditReport.ActionSwitchTriggers) > 0 {
		b.WriteString("\n## Pending Action Switches (R2)\n\n")
		for _, d := range snap.AuditReport.ActionSwitchTriggers {
			fmt.Fprintf(&b, "- `%s`: %s\n", d.BeliefID, d.Explanation)
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderSimMarkdown renders a Markdown summary table for simulation results.
func RenderSimMarkdown(w io.Writer, results []sim.ScenarioResult) error {
	var b strings.Builder
	b.WriteString("# Episteme v2 Adversarial Simulator Report\n\n")
	for _, r := range results {
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", r.Title, r.Description)
		b.WriteString("| Updater | Mean Brier | Mean Log-Loss | Final Mean Pred | Alarm Rate | Mean Time to Detect |\n")
		b.WriteString("| :--- | :--- | :--- | :--- | :--- | :--- |\n")
		for _, st := range r.Stats {
			ttd := "-"
			if st.MeanTimeDetect > 0 {
				ttd = fmt.Sprintf("%.1f", st.MeanTimeDetect)
			}
			fmt.Fprintf(&b, "| `%s` | %.4f | %.4f | %.1f%% | %.1f%% | %s |\n",
				st.Updater, st.MeanBrier, st.MeanLogLoss, st.FinalMeanPred*100, st.AlarmRate*100, ttd)
		}
		b.WriteString("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
