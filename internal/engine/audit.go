package engine

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

// OpenTension flags a breached INSTRUMENTAL_RULE empirical dependency not covered by a newer resolution.
type OpenTension struct {
	CommitmentID         string  `json:"commitment_id"`
	CommitmentTitle      string  `json:"commitment_title"`
	BeliefID             string  `json:"belief_id"`
	RequiredHypothesisID string  `json:"required_hypothesis_id"`
	MinProbability       float64 `json:"min_probability"`
	CurrentProbability   float64 `json:"current_probability"`
}

// OverdueAudit flags a TERMINAL_VALUE commitment whose natural counterexample review is due.
type OverdueAudit struct {
	CommitmentID       string     `json:"commitment_id"`
	CommitmentTitle    string     `json:"commitment_title"`
	CounterexampleTest string     `json:"counterexample_test"`
	ReviewCadenceDays  int32      `json:"review_cadence_days"`
	LastAuditedAt      *time.Time `json:"last_audited_at,omitempty"`
	DaysSinceAudit     int        `json:"days_since_audit"`
}

// ResolvedTensionState tracks the latest resolution for a (commitment, belief) pair.
type ResolvedTensionState struct {
	EventSeq   int
	Timestamp  time.Time
	Resolution *epistemev2pb.TensionResolved
}

// AuditEntry tracks the latest recorded counterexample audit for a TERMINAL_VALUE commitment.
type AuditEntry struct {
	Timestamp time.Time
	Record    *epistemev2pb.AuditRecorded
}

// AuditReport summarizes all A2, A4, A5, A6, and R2 findings across the ledger.
type AuditReport struct {
	GeneratedAt          time.Time          `json:"generated_at"`
	OpenTensions         []OpenTension      `json:"open_tensions,omitempty"`
	OverdueAudits        []OverdueAudit     `json:"overdue_audits,omitempty"`
	CalibrationAlerts    []CalibrationAlert `json:"calibration_alerts,omitempty"`
	UnknownMassAlerts    []UnknownMassAlert `json:"unknown_mass_alerts,omitempty"`
	ActionSwitchTriggers []ActionDecision   `json:"action_switch_triggers,omitempty"`
	Clean                bool               `json:"clean"`
}

// CalibrationAlert links a belief ID to its triggered CalibrationReport.
type CalibrationAlert struct {
	BeliefID string            `json:"belief_id"`
	Title    string            `json:"title"`
	Report   CalibrationReport `json:"report"`
}

// UnknownMassAlert flags a belief whose H_other mass exceeds its A4 threshold.
type UnknownMassAlert struct {
	BeliefID    string  `json:"belief_id"`
	Title       string  `json:"title"`
	UnknownMass float64 `json:"unknown_mass"`
	Threshold   float64 `json:"threshold"`
}

// ValidateCommitment enforces strict A5 rules on INSTRUMENTAL_RULE and TERMINAL_VALUE commitments.
// When beliefs is non-nil, every referenced belief_id and required_hypothesis_id must exist.
func ValidateCommitment(c *epistemev2pb.Commitment, beliefs map[string]*BeliefState) error {
	if c == nil {
		return errors.New("commitment is required")
	}
	if strings.TrimSpace(c.Id) == "" {
		return errors.New("commitment id is required")
	}
	if strings.TrimSpace(c.Title) == "" {
		return fmt.Errorf("commitment %q: title is required", c.Id)
	}
	if strings.TrimSpace(c.Statement) == "" {
		return fmt.Errorf("commitment %q: statement is required", c.Id)
	}

	switch c.Kind {
	case epistemev2pb.CommitmentKind_COMMITMENT_KIND_INSTRUMENTAL_RULE:
		if len(c.Dependencies) == 0 {
			return fmt.Errorf("commitment %q (INSTRUMENTAL_RULE): at least one EmpiricalDependency is required", c.Id)
		}
		for i, dep := range c.Dependencies {
			if strings.TrimSpace(dep.BeliefId) == "" {
				return fmt.Errorf("commitment %q dependency[%d]: belief_id is required", c.Id, i)
			}
			if strings.TrimSpace(dep.RequiredHypothesisId) == "" {
				return fmt.Errorf("commitment %q dependency[%d]: required_hypothesis_id is required", c.Id, i)
			}
			if dep.MinProbability <= 0 || dep.MinProbability >= 1 || math.IsNaN(dep.MinProbability) || math.IsInf(dep.MinProbability, 0) {
				return fmt.Errorf("commitment %q dependency[%d]: min_probability must be in (0, 1), got %v", c.Id, i, dep.MinProbability)
			}
			if beliefs != nil {
				b, ok := beliefs[dep.BeliefId]
				if !ok {
					return fmt.Errorf("commitment %q dependency[%d]: belief %q not found", c.Id, i, dep.BeliefId)
				}
				if _, ok := b.Probs[dep.RequiredHypothesisId]; !ok {
					return fmt.Errorf("commitment %q dependency[%d]: hypothesis %q not found in belief %q", c.Id, i, dep.RequiredHypothesisId, dep.BeliefId)
				}
			}
		}
	case epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE:
		if strings.TrimSpace(c.CounterexampleTest) == "" {
			return fmt.Errorf("commitment %q (TERMINAL_VALUE): non-empty counterexample_test is required", c.Id)
		}
		if c.ReviewCadenceDays <= 0 {
			return fmt.Errorf("commitment %q (TERMINAL_VALUE): review_cadence_days must be > 0, got %d", c.Id, c.ReviewCadenceDays)
		}
		for i, dep := range c.Dependencies {
			if strings.TrimSpace(dep.BeliefId) == "" {
				return fmt.Errorf("commitment %q dependency[%d]: belief_id is required", c.Id, i)
			}
			if strings.TrimSpace(dep.RequiredHypothesisId) == "" {
				return fmt.Errorf("commitment %q dependency[%d]: required_hypothesis_id is required", c.Id, i)
			}
			if dep.MinProbability != 0 && (dep.MinProbability < 0 || dep.MinProbability >= 1 || math.IsNaN(dep.MinProbability) || math.IsInf(dep.MinProbability, 0)) {
				return fmt.Errorf("commitment %q dependency[%d]: min_probability must be in (0, 1), got %v", c.Id, i, dep.MinProbability)
			}
			if beliefs != nil {
				b, ok := beliefs[dep.BeliefId]
				if !ok {
					return fmt.Errorf("commitment %q dependency[%d]: belief %q not found", c.Id, i, dep.BeliefId)
				}
				if _, ok := b.Probs[dep.RequiredHypothesisId]; !ok {
					return fmt.Errorf("commitment %q dependency[%d]: hypothesis %q not found in belief %q", c.Id, i, dep.RequiredHypothesisId, dep.BeliefId)
				}
			}
		}
	default:
		return fmt.Errorf("commitment %q: kind must be INSTRUMENTAL_RULE or TERMINAL_VALUE", c.Id)
	}

	return nil
}

// TensionKey identifies a (commitment, belief) conflict pair without delimiter collisions.
func TensionKey(commitmentID, beliefID string) string {
	return fmt.Sprintf("%d:%s|%s", len(commitmentID), commitmentID, beliefID)
}

// RunAudit executes the full A2, A4, A5, A6, and R2 audit across beliefs and commitments.
func RunAudit(
	beliefs map[string]*BeliefState,
	commitments []*epistemev2pb.Commitment,
	resolvedTensions map[string]ResolvedTensionState,
	lastAudits map[string]AuditEntry,
	now time.Time,
) AuditReport {
	report := AuditReport{GeneratedAt: now.UTC()}

	sortedCommitments := make([]*epistemev2pb.Commitment, len(commitments))
	copy(sortedCommitments, commitments)
	sort.Slice(sortedCommitments, func(i, j int) bool {
		return sortedCommitments[i].Id < sortedCommitments[j].Id
	})

	for _, c := range sortedCommitments {
		if c.Kind == epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE {
			cadence := time.Duration(c.ReviewCadenceDays) * 24 * time.Hour
			entry, hasAudit := lastAudits[c.Id]
			if !hasAudit || (entry.Record != nil && !entry.Record.Passed) {
				daysSince := -1
				var lastAt *time.Time
				if hasAudit {
					t := entry.Timestamp
					lastAt = &t
					daysSince = int(now.Sub(entry.Timestamp).Hours() / 24)
				}
				report.OverdueAudits = append(report.OverdueAudits, OverdueAudit{
					CommitmentID:       c.Id,
					CommitmentTitle:    c.Title,
					CounterexampleTest: c.CounterexampleTest,
					ReviewCadenceDays:  c.ReviewCadenceDays,
					LastAuditedAt:      lastAt,
					DaysSinceAudit:     daysSince,
				})
			} else if now.Sub(entry.Timestamp) > cadence {
				t := entry.Timestamp
				report.OverdueAudits = append(report.OverdueAudits, OverdueAudit{
					CommitmentID:       c.Id,
					CommitmentTitle:    c.Title,
					CounterexampleTest: c.CounterexampleTest,
					ReviewCadenceDays:  c.ReviewCadenceDays,
					LastAuditedAt:      &t,
					DaysSinceAudit:     int(now.Sub(entry.Timestamp).Hours() / 24),
				})
			}
		}

		for _, dep := range c.Dependencies {
			b, ok := beliefs[dep.BeliefId]
			if !ok {
				continue
			}
			currProb := b.Probs[dep.RequiredHypothesisId]
			if currProb >= dep.MinProbability {
				continue
			}
			if res, ok := resolvedTensions[TensionKey(c.Id, dep.BeliefId)]; ok && res.EventSeq >= b.LastEventSeq {
				continue
			}
			report.OpenTensions = append(report.OpenTensions, OpenTension{
				CommitmentID:         c.Id,
				CommitmentTitle:      c.Title,
				BeliefID:             dep.BeliefId,
				RequiredHypothesisID: dep.RequiredHypothesisId,
				MinProbability:       dep.MinProbability,
				CurrentProbability:   currProb,
			})
		}
	}

	beliefIDs := make([]string, 0, len(beliefs))
	for id := range beliefs {
		beliefIDs = append(beliefIDs, id)
	}
	sort.Strings(beliefIDs)

	for _, id := range beliefIDs {
		b := beliefs[id]
		cal := EvaluateCalibration(b.History, b.Spec.CalibrationConfig, b.UnknownMass())
		if cal.ReviewTriggered {
			report.CalibrationAlerts = append(report.CalibrationAlerts, CalibrationAlert{
				BeliefID: id,
				Title:    b.Spec.Title,
				Report:   cal,
			})
		}
		if b.UnknownThresholdExceeded() {
			report.UnknownMassAlerts = append(report.UnknownMassAlerts, UnknownMassAlert{
				BeliefID:    id,
				Title:       b.Spec.Title,
				UnknownMass: b.UnknownMass(),
				Threshold:   b.Spec.CalibrationConfig.UnknownMassThreshold,
			})
		}
		if dec := EvaluateActionPolicy(b); dec != nil && dec.ShouldSwitch {
			report.ActionSwitchTriggers = append(report.ActionSwitchTriggers, *dec)
		}
	}

	report.Clean = len(report.OpenTensions) == 0 &&
		len(report.OverdueAudits) == 0 &&
		len(report.CalibrationAlerts) == 0 &&
		len(report.UnknownMassAlerts) == 0 &&
		len(report.ActionSwitchTriggers) == 0
	return report
}
