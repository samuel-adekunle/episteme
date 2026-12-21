package engine

import (
	"errors"
	"fmt"
	"math"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

// ActionDecision is the R2 decoupled expected-utility recommendation for a belief.
type ActionDecision struct {
	BeliefID        string             `json:"belief_id"`
	CurrentActionID string             `json:"current_action_id"`
	BestActionID    string             `json:"best_action_id"`
	CurrentEV       float64            `json:"current_ev"`
	BestEV          float64            `json:"best_ev"`
	NetGain         float64            `json:"net_gain"`
	SwitchingCost   float64            `json:"switching_cost"`
	ShouldSwitch    bool               `json:"should_switch"`
	ExpectedValues  map[string]float64 `json:"expected_values"`
	Explanation     string             `json:"explanation"`
}

func validateActionPolicy(policy *epistemev2pb.ActionPolicy, probs map[string]float64) error {
	if policy == nil {
		return nil
	}
	if policy.SwitchingCost < 0 || math.IsNaN(policy.SwitchingCost) || math.IsInf(policy.SwitchingCost, 0) {
		return fmt.Errorf("switching_cost must be finite and >= 0, got %v", policy.SwitchingCost)
	}
	if len(policy.Actions) == 0 {
		return errors.New("action_policy requires at least one action")
	}

	seen := make(map[string]bool, len(policy.Actions))
	for _, a := range policy.Actions {
		if a.ActionId == "" {
			return errors.New("action_id cannot be empty")
		}
		if seen[a.ActionId] {
			return fmt.Errorf("duplicate action_id %q", a.ActionId)
		}
		seen[a.ActionId] = true
		for hID := range probs {
			u, ok := a.UtilityByHypothesis[hID]
			if !ok {
				return fmt.Errorf("action %q missing utility for hypothesis %q", a.ActionId, hID)
			}
			if math.IsNaN(u) || math.IsInf(u, 0) {
				return fmt.Errorf("action %q utility for %q must be finite", a.ActionId, hID)
			}
		}
	}
	if policy.CurrentActionId == "" || !seen[policy.CurrentActionId] {
		return fmt.Errorf("current_action_id %q not present in action_policy.actions", policy.CurrentActionId)
	}
	return nil
}

// EvaluateActionPolicy computes EV(a) = sum_i p(H_i) U(a, H_i) and applies switching cost kappa.
// Probabilities are never mutated or dampened.
func EvaluateActionPolicy(state *BeliefState) *ActionDecision {
	if state == nil || state.Spec == nil || state.Spec.ActionPolicy == nil {
		return nil
	}
	policy := state.Spec.ActionPolicy
	evs := make(map[string]float64, len(policy.Actions))

	currentID := state.CurrentActionID
	if currentID == "" {
		currentID = policy.CurrentActionId
	}

	bestID := currentID
	bestEV := math.Inf(-1)
	currentEV := 0.0

	for _, a := range policy.Actions {
		ev := 0.0
		for _, hID := range state.Order {
			ev += state.Probs[hID] * a.UtilityByHypothesis[hID]
		}
		evs[a.ActionId] = ev
		if a.ActionId == currentID {
			currentEV = ev
			if bestID == currentID {
				bestEV = ev
			}
		}
	}

	// Strict > keeps current action on ties for stability.
	for _, a := range policy.Actions {
		if evs[a.ActionId] > bestEV {
			bestEV = evs[a.ActionId]
			bestID = a.ActionId
		}
	}

	netGain := bestEV - currentEV
	shouldSwitch := bestID != currentID && netGain > policy.SwitchingCost

	var explanation string
	switch {
	case bestID == currentID:
		explanation = fmt.Sprintf("stay on %s (highest EV %.3f)", currentID, currentEV)
	case shouldSwitch:
		explanation = fmt.Sprintf("switch %s -> %s: net gain %.3f exceeds switching cost %.3f", currentID, bestID, netGain, policy.SwitchingCost)
	default:
		explanation = fmt.Sprintf("hold %s despite %s having +%.3f EV (below switching cost %.3f)", currentID, bestID, netGain, policy.SwitchingCost)
	}

	return &ActionDecision{
		BeliefID:        state.Spec.Id,
		CurrentActionID: currentID,
		BestActionID:    bestID,
		CurrentEV:       currentEV,
		BestEV:          bestEV,
		NetGain:         netGain,
		SwitchingCost:   policy.SwitchingCost,
		ShouldSwitch:    shouldSwitch,
		ExpectedValues:  evs,
		Explanation:     explanation,
	}
}
