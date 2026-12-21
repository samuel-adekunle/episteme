package engine

import (
	"math"
	"time"

	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

const logLossClampEps = 1e-6

// ResolvedForecast records a scored pre-registered forecast using immutable p_before.
type ResolvedForecast struct {
	PredictionID string    `json:"prediction_id"`
	BeliefID     string    `json:"belief_id"`
	Statement    string    `json:"statement"`
	PBefore      float64   `json:"p_before"`
	Outcome      int       `json:"outcome"`
	Brier        float64   `json:"brier"`
	LogLoss      float64   `json:"log_loss"`
	ResolvedAt   time.Time `json:"resolved_at"`
	Note         string    `json:"note,omitempty"`
}

// CalibrationReport summarizes the A2 Dual Gate and A4 misspecification status.
type CalibrationReport struct {
	SampleCount       int      `json:"sample_count"`
	WindowCount       int      `json:"window_count"`
	MeanBrier         float64  `json:"mean_brier"`
	MeanLogLoss       float64  `json:"mean_log_loss"`
	BaseRate          float64  `json:"base_rate"`
	BaseRateBrier     float64  `json:"base_rate_brier"`
	BaseRateLogLoss   float64  `json:"base_rate_log_loss"`
	BaseRateRegret    float64  `json:"base_rate_regret"`
	BiasZScore        float64  `json:"bias_z_score"`
	ExcessBrierZScore float64  `json:"excess_brier_z_score"`
	UnknownMass       float64  `json:"unknown_mass"`
	ReviewTriggered   bool     `json:"review_triggered"`
	Reasons           []string `json:"reasons,omitempty"`
}

// BrierScore computes (p - y)^2.
func BrierScore(p float64, outcome int) float64 {
	d := p - float64(outcome)
	return d * d
}

// LogLossScore computes -[y log(p) + (1-y) log(1-p)] with clamping to avoid infinities.
func LogLossScore(p float64, outcome int) float64 {
	pc := clamp(p, logLossClampEps, 1.0-logLossClampEps)
	if outcome == 1 {
		return -math.Log(pc)
	}
	return -math.Log(1.0 - pc)
}

// EvaluateCalibration computes the A2 Dual Gate metrics over a belief's resolved forecast history.
func EvaluateCalibration(history []ResolvedForecast, cfg *epistemev2pb.CalibrationConfig, unknownMass float64) CalibrationReport {
	c := normalizeCalibrationConfig(cfg)
	rep := CalibrationReport{
		SampleCount: len(history),
		UnknownMass: unknownMass,
	}
	if len(history) == 0 {
		return rep
	}

	winSize := int(c.RegretWindow)
	start := 0
	if len(history) > winSize {
		start = len(history) - winSize
	}
	window := history[start:]
	rep.WindowCount = len(window)

	sumBrier := 0.0
	sumLogLoss := 0.0
	sumY := 0.0
	sumErr := 0.0
	sumVar := 0.0
	sumExcessBrier := 0.0
	sumBrierVar := 0.0

	for _, f := range window {
		p := f.PBefore
		y := float64(f.Outcome)
		b := BrierScore(p, f.Outcome)
		sumBrier += b
		sumLogLoss += LogLossScore(p, f.Outcome)
		sumY += y
		sumErr += y - p

		pq := p * (1.0 - p)
		sumVar += pq
		sumExcessBrier += b - pq
		oneMinus2P := 1.0 - 2.0*p
		sumBrierVar += pq * oneMinus2P * oneMinus2P
	}

	n := float64(len(window))
	rep.MeanBrier = sumBrier / n
	rep.MeanLogLoss = sumLogLoss / n
	rep.BaseRate = sumY / n

	baseBrierSum := 0.0
	baseLogLossSum := 0.0
	for _, f := range window {
		baseBrierSum += BrierScore(rep.BaseRate, f.Outcome)
		baseLogLossSum += LogLossScore(rep.BaseRate, f.Outcome)
	}
	rep.BaseRateBrier = baseBrierSum / n
	rep.BaseRateLogLoss = baseLogLossSum / n
	unbiasedBaseBrier := rep.BaseRateBrier
	if n > 1 {
		unbiasedBaseBrier = rep.BaseRateBrier * n / (n - 1.0)
	}
	rep.BaseRateRegret = rep.MeanBrier - unbiasedBaseBrier

	if sumVar > 1e-12 {
		rep.BiasZScore = sumErr / math.Sqrt(sumVar)
	}
	if sumBrierVar > 1e-12 {
		rep.ExcessBrierZScore = sumExcessBrier / math.Sqrt(sumBrierVar)
	}

	if len(window) < int(c.MinSamples) {
		return rep
	}

	if math.Abs(rep.BiasZScore) > c.ZThreshold {
		rep.ReviewTriggered = true
		rep.Reasons = append(rep.Reasons, "bias_zscore")
	}
	if rep.ExcessBrierZScore > c.ZThreshold {
		rep.ReviewTriggered = true
		rep.Reasons = append(rep.Reasons, "excess_brier_zscore")
	}
	if rep.BaseRateRegret > c.RegretMargin {
		rep.ReviewTriggered = true
		rep.Reasons = append(rep.Reasons, "base_rate_regret")
	}
	return rep
}
