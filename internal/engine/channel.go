package engine

import (
	"errors"
	"fmt"
	"math"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

// EvaluateChannel compiles a typed SignalChannel into positive likelihoods P(signal | H_i).
func EvaluateChannel(spec *epistemev2pb.BeliefSpec, ch *epistemev2pb.SignalChannel) (map[string]float64, error) {
	if spec == nil {
		return nil, errors.New("belief spec is required")
	}
	if ch == nil || ch.Channel == nil {
		return nil, errors.New("signal channel payload is required")
	}

	known := make(map[string]*epistemev2pb.Hypothesis, len(spec.Hypotheses))
	for _, h := range spec.Hypotheses {
		known[h.Id] = h
	}

	switch c := ch.Channel.(type) {
	case *epistemev2pb.SignalChannel_Direct:
		return evalDirect(spec, known, c.Direct)
	case *epistemev2pb.SignalChannel_BiasedSource:
		return evalBiasedSource(spec, known, c.BiasedSource)
	case *epistemev2pb.SignalChannel_NoisyAnomaly:
		return evalNoisyAnomaly(spec, c.NoisyAnomaly)
	case *epistemev2pb.SignalChannel_RawLikelihoods:
		return evalRawLikelihoods(spec, c.RawLikelihoods)
	default:
		return nil, fmt.Errorf("unsupported signal channel type %T", c)
	}
}

func evalDirect(spec *epistemev2pb.BeliefSpec, known map[string]*epistemev2pb.Hypothesis, d *epistemev2pb.DirectSignal) (map[string]float64, error) {
	if d == nil {
		return nil, errors.New("direct signal is required")
	}
	if _, ok := known[d.TargetHypothesisId]; !ok {
		return nil, fmt.Errorf("direct signal target hypothesis %q not found in belief %q", d.TargetHypothesisId, spec.Id)
	}
	if math.IsNaN(d.LogLikelihoodRatio) || math.IsInf(d.LogLikelihoodRatio, 0) {
		return nil, fmt.Errorf("direct signal log_likelihood_ratio must be finite, got %v", d.LogLikelihoodRatio)
	}

	// Shift by max log-likelihood so outputs stay bounded in (0, 1] without overflow.
	maxLog := 0.0
	if d.LogLikelihoodRatio > maxLog {
		maxLog = d.LogLikelihoodRatio
	}
	likes := make(map[string]float64, len(spec.Hypotheses))
	for _, h := range spec.Hypotheses {
		logL := 0.0
		if h.Id == d.TargetHypothesisId {
			logL = d.LogLikelihoodRatio
		}
		l := math.Exp(logL - maxLog)
		if l == 0 {
			l = math.SmallestNonzeroFloat64
		}
		likes[h.Id] = l
	}
	return likes, nil
}

func evalBiasedSource(spec *epistemev2pb.BeliefSpec, known map[string]*epistemev2pb.Hypothesis, b *epistemev2pb.BiasedSourceSignal) (map[string]float64, error) {
	if b == nil {
		return nil, errors.New("biased_source signal is required")
	}
	repH, ok := known[b.ReportedHypothesisId]
	if !ok {
		return nil, fmt.Errorf("biased source reported hypothesis %q not found in belief %q", b.ReportedHypothesisId, spec.Id)
	}
	prefH, ok := known[b.PreferredHypothesisId]
	if !ok {
		return nil, fmt.Errorf("biased source preferred hypothesis %q not found in belief %q", b.PreferredHypothesisId, spec.Id)
	}
	if repH.IsUnknown {
		return nil, fmt.Errorf("biased source reported hypothesis %q cannot be unknown", b.ReportedHypothesisId)
	}
	if prefH.IsUnknown {
		return nil, fmt.Errorf("biased source preferred hypothesis %q cannot be unknown", b.PreferredHypothesisId)
	}
	namedCount := 0
	for _, h := range spec.Hypotheses {
		if !h.IsUnknown {
			namedCount++
		}
	}
	if namedCount < 2 {
		return nil, fmt.Errorf("biased source requires at least 2 named hypotheses, got %d", namedCount)
	}
	if b.BaseAccuracy <= 0.5 || b.BaseAccuracy >= 1.0 || math.IsNaN(b.BaseAccuracy) || math.IsInf(b.BaseAccuracy, 0) {
		return nil, fmt.Errorf("biased source base_accuracy must be in (0.5, 1.0), got %v", b.BaseAccuracy)
	}
	if b.BiasRate < 0.0 || b.BiasRate > 1.0 || math.IsNaN(b.BiasRate) || math.IsInf(b.BiasRate, 0) {
		return nil, fmt.Errorf("biased source bias_rate must be in [0.0, 1.0], got %v", b.BiasRate)
	}

	k := float64(namedCount)
	r := b.BaseAccuracy
	a := b.BiasRate
	likes := make(map[string]float64, len(spec.Hypotheses))

	if b.ReportedHypothesisId == b.PreferredHypothesisId {
		// Self-serving report: normalized across K named hypotheses; as a -> 1, likelihood ratio collapses toward 1.
		for _, h := range spec.Hypotheses {
			switch {
			case h.IsUnknown:
				likes[h.Id] = a + (1.0-a)*(1.0/k)
			case h.Id == b.PreferredHypothesisId:
				likes[h.Id] = r + a*(1.0-r)
			default:
				likes[h.Id] = a + (1.0-a)*((1.0-r)/(k-1.0))
			}
		}
		return likes, nil
	}

	// Costly report against the source's own interest: (1 - a_eff) cancels on normalization,
	// preserving the diagnostic likelihood ratio r / ((1 - r) / (K - 1)).
	aEff := math.Min(a, 0.999)
	scale := 1.0 - aEff
	for _, h := range spec.Hypotheses {
		switch {
		case h.IsUnknown:
			likes[h.Id] = scale * (1.0 / k)
		case h.Id == b.ReportedHypothesisId:
			likes[h.Id] = scale * r
		default:
			likes[h.Id] = scale * ((1.0 - r) / (k - 1.0))
		}
	}
	return likes, nil
}

func evalNoisyAnomaly(spec *epistemev2pb.BeliefSpec, n *epistemev2pb.NoisyAnomalySignal) (map[string]float64, error) {
	if n == nil {
		return nil, errors.New("noisy_anomaly signal is required")
	}
	if n.Surprise < 0.0 || n.Surprise > 1.0 || math.IsNaN(n.Surprise) || math.IsInf(n.Surprise, 0) {
		return nil, fmt.Errorf("noisy_anomaly surprise must be in [0.0, 1.0], got %v", n.Surprise)
	}
	if n.GlitchFloor <= 0.0 || n.GlitchFloor >= 1.0 || math.IsNaN(n.GlitchFloor) || math.IsInf(n.GlitchFloor, 0) {
		return nil, fmt.Errorf("noisy_anomaly glitch_floor must be in (0.0, 1.0), got %v", n.GlitchFloor)
	}

	g := n.GlitchFloor
	s := n.Surprise
	likes := make(map[string]float64, len(spec.Hypotheses))
	for _, h := range spec.Hypotheses {
		if h.IsUnknown {
			likes[h.Id] = g + (1.0-g)*0.5
		} else {
			likes[h.Id] = g + (1.0-g)*(1.0-s)
		}
	}
	return likes, nil
}

func evalRawLikelihoods(spec *epistemev2pb.BeliefSpec, raw *epistemev2pb.RawLikelihoodsSignal) (map[string]float64, error) {
	if raw == nil || len(raw.Likelihoods) == 0 {
		return nil, errors.New("raw_likelihoods map is required")
	}
	likes := make(map[string]float64, len(spec.Hypotheses))
	for _, h := range spec.Hypotheses {
		l, ok := raw.Likelihoods[h.Id]
		if !ok {
			return nil, fmt.Errorf("raw_likelihoods missing hypothesis %q", h.Id)
		}
		if l <= 0 || math.IsNaN(l) || math.IsInf(l, 0) {
			return nil, fmt.Errorf("raw_likelihoods for %q must be finite and > 0, got %v", h.Id, l)
		}
		likes[h.Id] = l
	}
	return likes, nil
}
