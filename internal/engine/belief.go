package engine

import (
	"errors"
	"fmt"
	"math"
	"time"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
	"google.golang.org/protobuf/proto"
)

const (
	DefaultEpsilon              = 1e-3
	DefaultUnknownPrior         = 0.05
	DefaultZThreshold           = 2.5
	DefaultRegretWindow         = 20
	DefaultRegretMargin         = 0.08
	DefaultMinSamples           = 10
	DefaultUnknownMassThreshold = 0.30
)

// BeliefState holds the live simplex probabilities, forecasts, and metadata for one belief in M.
type BeliefState struct {
	Spec            *epistemev2pb.BeliefSpec
	Order           []string
	Probs           map[string]float64
	PredictiveProbs map[string]float64
	UnknownID       string
	CurrentActionID string
	History         []ResolvedForecast
	SignalCount     int
	CreatedAt       time.Time
	LastUpdatedAt   time.Time
	LastEventSeq    int
}

// DefaultCalibrationConfig returns standard Dual Gate and A4 thresholds.
func DefaultCalibrationConfig() *epistemev2pb.CalibrationConfig {
	return &epistemev2pb.CalibrationConfig{
		ZThreshold:           DefaultZThreshold,
		RegretWindow:         DefaultRegretWindow,
		RegretMargin:         DefaultRegretMargin,
		MinSamples:           DefaultMinSamples,
		UnknownMassThreshold: DefaultUnknownMassThreshold,
	}
}

func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func normalizeCalibrationConfig(cfg *epistemev2pb.CalibrationConfig) *epistemev2pb.CalibrationConfig {
	out := DefaultCalibrationConfig()
	if cfg == nil {
		return out
	}
	if isFiniteFloat(cfg.ZThreshold) && cfg.ZThreshold > 0 {
		out.ZThreshold = cfg.ZThreshold
	}
	if cfg.RegretWindow > 0 {
		out.RegretWindow = cfg.RegretWindow
	}
	if isFiniteFloat(cfg.RegretMargin) && cfg.RegretMargin > 0 {
		out.RegretMargin = cfg.RegretMargin
	}
	if cfg.MinSamples > 0 {
		out.MinSamples = cfg.MinSamples
	}
	if out.MinSamples > out.RegretWindow {
		out.MinSamples = out.RegretWindow
	}
	if isFiniteFloat(cfg.UnknownMassThreshold) && cfg.UnknownMassThreshold > 0 && cfg.UnknownMassThreshold < 1.0 {
		out.UnknownMassThreshold = cfg.UnknownMassThreshold
	}
	return out
}

// DefaultBinaryBeliefSpec builds a {true, false, unknown} simplex belief spec.
func DefaultBinaryBeliefSpec(id, title, falsification string, priorTrue, unknownPrior float64) (*epistemev2pb.BeliefSpec, error) {
	if priorTrue <= 0 || priorTrue >= 1 || math.IsNaN(priorTrue) || math.IsInf(priorTrue, 0) {
		return nil, fmt.Errorf("priorTrue must be in (0, 1), got %v", priorTrue)
	}
	if unknownPrior <= 0 || unknownPrior >= 0.9 || math.IsNaN(unknownPrior) || math.IsInf(unknownPrior, 0) {
		return nil, fmt.Errorf("unknownPrior must be in (0, 0.9), got %v", unknownPrior)
	}
	named := 1.0 - unknownPrior
	return &epistemev2pb.BeliefSpec{
		Id:                    id,
		Title:                 title,
		FalsificationCriteria: falsification,
		Epsilon:               DefaultEpsilon,
		Hypotheses: []*epistemev2pb.Hypothesis{
			{
				Id:             "true",
				Label:          "True",
				Prior:          priorTrue * named,
				PredictiveProb: 0.95,
				IsUnknown:      false,
			},
			{
				Id:             "false",
				Label:          "False",
				Prior:          (1.0 - priorTrue) * named,
				PredictiveProb: 0.05,
				IsUnknown:      false,
			},
			{
				Id:             "unknown",
				Label:          "Wrong Framing (Unknown)",
				Prior:          unknownPrior,
				PredictiveProb: 0.50,
				IsUnknown:      true,
			},
		},
		CalibrationConfig: DefaultCalibrationConfig(),
	}, nil
}

// NewBeliefState validates a BeliefSpec and constructs its live BeliefState.
func NewBeliefState(spec *epistemev2pb.BeliefSpec) (*BeliefState, error) {
	if spec == nil {
		return nil, errors.New("belief spec is required")
	}
	if spec.Id == "" {
		return nil, errors.New("belief id is required")
	}
	if spec.FalsificationCriteria == "" {
		return nil, fmt.Errorf("belief %q: falsification_criteria is required", spec.Id)
	}
	if len(spec.Hypotheses) < 2 {
		return nil, fmt.Errorf("belief %q: at least 2 hypotheses are required", spec.Id)
	}

	cloned := proto.Clone(spec).(*epistemev2pb.BeliefSpec)
	if cloned.Epsilon == 0 {
		cloned.Epsilon = DefaultEpsilon
	}
	if cloned.Epsilon <= 0 || math.IsNaN(cloned.Epsilon) || math.IsInf(cloned.Epsilon, 0) {
		return nil, fmt.Errorf("belief %q: epsilon must be > 0, got %v", cloned.Id, cloned.Epsilon)
	}
	if float64(len(cloned.Hypotheses))*cloned.Epsilon >= 1.0 {
		return nil, fmt.Errorf("belief %q: len(hypotheses)*epsilon must be < 1", cloned.Id)
	}
	cloned.CalibrationConfig = normalizeCalibrationConfig(cloned.CalibrationConfig)

	order := make([]string, 0, len(cloned.Hypotheses))
	probs := make(map[string]float64, len(cloned.Hypotheses))
	predProbs := make(map[string]float64, len(cloned.Hypotheses))
	unknownID := ""
	priorSum := 0.0

	for _, h := range cloned.Hypotheses {
		if h.Id == "" {
			return nil, fmt.Errorf("belief %q: hypothesis id cannot be empty", cloned.Id)
		}
		if _, dup := probs[h.Id]; dup {
			return nil, fmt.Errorf("belief %q: duplicate hypothesis id %q", cloned.Id, h.Id)
		}
		if h.Prior <= 0 || math.IsNaN(h.Prior) || math.IsInf(h.Prior, 0) {
			return nil, fmt.Errorf("belief %q hypothesis %q: prior must be finite and > 0, got %v", cloned.Id, h.Id, h.Prior)
		}
		if h.PredictiveProb < 0 || h.PredictiveProb > 1 || math.IsNaN(h.PredictiveProb) || math.IsInf(h.PredictiveProb, 0) {
			return nil, fmt.Errorf("belief %q hypothesis %q: predictive_prob must be in [0, 1], got %v", cloned.Id, h.Id, h.PredictiveProb)
		}
		if h.IsUnknown {
			if unknownID != "" {
				return nil, fmt.Errorf("belief %q: at most one hypothesis may set is_unknown=true", cloned.Id)
			}
			unknownID = h.Id
		}
		order = append(order, h.Id)
		probs[h.Id] = h.Prior
		predProbs[h.Id] = h.PredictiveProb
		priorSum += h.Prior
	}
	if unknownID == "" {
		return nil, fmt.Errorf("belief %q: exactly one hypothesis must set is_unknown=true", cloned.Id)
	}

	for _, id := range order {
		probs[id] /= priorSum
	}
	projectCromwell(order, probs, cloned.Epsilon)

	currentActionID := ""
	if cloned.ActionPolicy != nil {
		if err := validateActionPolicy(cloned.ActionPolicy, probs); err != nil {
			return nil, fmt.Errorf("belief %q: %w", cloned.Id, err)
		}
		currentActionID = cloned.ActionPolicy.CurrentActionId
	}

	return &BeliefState{
		Spec:            cloned,
		Order:           order,
		Probs:           probs,
		PredictiveProbs: predProbs,
		UnknownID:       unknownID,
		CurrentActionID: currentActionID,
	}, nil
}

// Clone returns a deep copy of the BeliefState.
func (s *BeliefState) Clone() *BeliefState {
	order := make([]string, len(s.Order))
	copy(order, s.Order)
	probs := make(map[string]float64, len(s.Probs))
	for k, v := range s.Probs {
		probs[k] = v
	}
	predProbs := make(map[string]float64, len(s.PredictiveProbs))
	for k, v := range s.PredictiveProbs {
		predProbs[k] = v
	}
	hist := make([]ResolvedForecast, len(s.History))
	copy(hist, s.History)
	return &BeliefState{
		Spec:            proto.Clone(s.Spec).(*epistemev2pb.BeliefSpec),
		Order:           order,
		Probs:           probs,
		PredictiveProbs: predProbs,
		UnknownID:       s.UnknownID,
		CurrentActionID: s.CurrentActionID,
		History:         hist,
		SignalCount:     s.SignalCount,
		CreatedAt:       s.CreatedAt,
		LastUpdatedAt:   s.LastUpdatedAt,
		LastEventSeq:    s.LastEventSeq,
	}
}

// MarginalPredictiveProb returns P(Y=1) = sum_i p(H_i) * q_i clamped to [eps, 1-eps].
func (s *BeliefState) MarginalPredictiveProb() float64 {
	sum := 0.0
	for _, id := range s.Order {
		sum += s.Probs[id] * s.PredictiveProbs[id]
	}
	return clamp(sum, s.Spec.Epsilon, 1.0-s.Spec.Epsilon)
}

// UnknownMass returns the current probability assigned to H_other.
func (s *BeliefState) UnknownMass() float64 {
	return s.Probs[s.UnknownID]
}

// UnknownThresholdExceeded reports whether H_other exceeds the configured A4 threshold.
func (s *BeliefState) UnknownThresholdExceeded() bool {
	return s.UnknownMass() > s.Spec.CalibrationConfig.UnknownMassThreshold
}

// ApplyLikelihoods performs an exact log-space Bayes update followed by Cromwell projection.
func (s *BeliefState) ApplyLikelihoods(likes map[string]float64) error {
	logPost := make([]float64, len(s.Order))
	maxLog := math.Inf(-1)

	for i, id := range s.Order {
		l, ok := likes[id]
		if !ok {
			return fmt.Errorf("missing likelihood for hypothesis %q", id)
		}
		if l <= 0 || math.IsNaN(l) || math.IsInf(l, 0) {
			return fmt.Errorf("likelihood for hypothesis %q must be finite and > 0, got %v", id, l)
		}
		lp := math.Log(s.Probs[id]) + math.Log(l)
		logPost[i] = lp
		if lp > maxLog {
			maxLog = lp
		}
	}

	sumExp := 0.0
	for _, lp := range logPost {
		sumExp += math.Exp(lp - maxLog)
	}
	logZ := maxLog + math.Log(sumExp)

	for i, id := range s.Order {
		s.Probs[id] = math.Exp(logPost[i] - logZ)
	}
	projectCromwell(s.Order, s.Probs, s.Spec.Epsilon)
	s.SignalCount++
	return nil
}

// ApplyChannel evaluates a SignalChannel and applies the resulting likelihood update.
func (s *BeliefState) ApplyChannel(ch *epistemev2pb.SignalChannel) (map[string]float64, error) {
	likes, err := EvaluateChannel(s.Spec, ch)
	if err != nil {
		return nil, err
	}
	if err := s.ApplyLikelihoods(likes); err != nil {
		return nil, err
	}
	return likes, nil
}

// projectCromwell projects a positive probability vector onto {p >= eps, sum(p) = 1}.
func projectCromwell(order []string, probs map[string]float64, eps float64) {
	fixed := make(map[string]bool, len(order))
	for {
		changed := false
		remaining := 1.0
		freeSum := 0.0
		for _, id := range order {
			if fixed[id] {
				remaining -= eps
			} else {
				freeSum += probs[id]
			}
		}
		if freeSum <= 0 {
			even := remaining / float64(len(order)-len(fixed))
			for _, id := range order {
				if fixed[id] {
					probs[id] = eps
				} else {
					probs[id] = even
				}
			}
			return
		}
		scale := remaining / freeSum
		for _, id := range order {
			if fixed[id] {
				probs[id] = eps
				continue
			}
			scaled := probs[id] * scale
			if scaled < eps {
				probs[id] = eps
				fixed[id] = true
				changed = true
			} else {
				probs[id] = scaled
			}
		}
		if !changed {
			return
		}
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
