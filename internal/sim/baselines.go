package sim

import (
	"math"

	"github.com/samuel-adekunle/episteme/internal/engine"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

// SimEvent is one synthetic observation + realized outcome delivered to every updater.
type SimEvent struct {
	Step                int
	Channel             *epistemev2pb.SignalChannel
	Direction  int     // +1 supports true, -1 refutes true
	Weight     float64 // raw magnitude >= 0
	Outcome    int
	HasOutcome bool
}

// Updater abstracts each epistemic framework evaluated in the simulator.
type Updater interface {
	Name() string
	// Predict returns the pre-registered marginal forecast p_before for Y=1.
	Predict() float64
	// Update ingests a signal and optional outcome, returning whether a review alarm fired.
	Update(ev SimEvent) (alarm bool)
}

// NewUpdaters builds the updaters compared for a given scenario.
func NewUpdaters(s *epistemev2pb.SimScenario) []Updater {
	prior := clampProb(s.InitialPrior, 0.05, 0.95)
	return []Updater{
		newV2Updater(prior),
		newNaiveBayesUpdater(prior),
		newDogmaticUpdater(prior, 0.75, s.RevisionCost),
	}
}

type v2Updater struct {
	state   *engine.BeliefState
	history []engine.ResolvedForecast
}

func newV2Updater(prior float64) *v2Updater {
	spec, _ := engine.DefaultBinaryBeliefSpec("sim", "Simulated belief", "repeated_miss", prior, 0.05)
	spec.CalibrationConfig = engine.DefaultCalibrationConfig()
	st, _ := engine.NewBeliefState(spec)
	return &v2Updater{state: st}
}

func (u *v2Updater) Name() string { return "v2_constitution" }

func (u *v2Updater) Predict() float64 {
	return u.state.MarginalPredictiveProb()
}

func (u *v2Updater) Update(ev SimEvent) bool {
	pBefore := u.state.MarginalPredictiveProb()
	if ev.Channel != nil {
		_, _ = u.state.ApplyChannel(ev.Channel)
	}
	if ev.HasOutcome {
		u.history = append(u.history, engine.ResolvedForecast{
			PBefore: pBefore,
			Outcome: ev.Outcome,
			Brier:   engine.BrierScore(pBefore, ev.Outcome),
			LogLoss: engine.LogLossScore(pBefore, ev.Outcome),
		})
	}
	cal := engine.EvaluateCalibration(u.history, u.state.Spec.CalibrationConfig, u.state.UnknownMass())
	return cal.ReviewTriggered || u.state.UnknownThresholdExceeded()
}

// naiveBayesUpdater applies raw log-likelihood updates with no bias discounting and no unknown state.
type naiveBayesUpdater struct {
	p       float64
	eps     float64
	history []engine.ResolvedForecast
}

func newNaiveBayesUpdater(prior float64) *naiveBayesUpdater {
	return &naiveBayesUpdater{
		p:   clampProb(prior, 1e-3, 1.0-1e-3),
		eps: 1e-3,
	}
}

func (u *naiveBayesUpdater) Name() string { return "naive_bayes" }

func (u *naiveBayesUpdater) Predict() float64 { return u.p }

func (u *naiveBayesUpdater) Update(ev SimEvent) bool {
	pBefore := u.p
	if ev.Channel != nil {
		logit := math.Log(u.p / (1.0 - u.p))
		step := float64(ev.Direction) * ev.Weight
		u.p = clampProb(1.0/(1.0+math.Exp(-(logit+step))), u.eps, 1.0-u.eps)
	}
	if ev.HasOutcome {
		u.history = append(u.history, engine.ResolvedForecast{
			PBefore: pBefore,
			Outcome: ev.Outcome,
			Brier:   engine.BrierScore(pBefore, ev.Outcome),
			LogLoss: engine.LogLossScore(pBefore, ev.Outcome),
		})
	}
	cal := engine.EvaluateCalibration(u.history, engine.DefaultCalibrationConfig(), 0)
	return cal.ReviewTriggered
}

// dogmaticUpdater refuses to update downward once confidence exceeds lockThreshold or when signal weight <= revisionCost.
type dogmaticUpdater struct {
	p             float64
	lockThreshold float64
	revisionCost  float64
	eps           float64
	history       []engine.ResolvedForecast
}

func newDogmaticUpdater(prior, lockThreshold, revisionCost float64) *dogmaticUpdater {
	return &dogmaticUpdater{
		p:             clampProb(prior, 1e-3, 1.0-1e-3),
		lockThreshold: lockThreshold,
		revisionCost:  revisionCost,
		eps:           1e-3,
	}
}

func (u *dogmaticUpdater) Name() string { return "dogmatic" }

func (u *dogmaticUpdater) Predict() float64 { return u.p }

func (u *dogmaticUpdater) Update(ev SimEvent) bool {
	pBefore := u.p
	if ev.Channel != nil {
		blocked := ev.Direction < 0 && (u.p >= u.lockThreshold || (u.revisionCost > 0 && ev.Weight <= u.revisionCost))
		if !blocked {
			logit := math.Log(u.p / (1.0 - u.p))
			step := float64(ev.Direction) * ev.Weight
			u.p = clampProb(1.0/(1.0+math.Exp(-(logit+step))), u.eps, 1.0-u.eps)
		}
	}
	if ev.HasOutcome {
		u.history = append(u.history, engine.ResolvedForecast{
			PBefore: pBefore,
			Outcome: ev.Outcome,
			Brier:   engine.BrierScore(pBefore, ev.Outcome),
			LogLoss: engine.LogLossScore(pBefore, ev.Outcome),
		})
	}
	cal := engine.EvaluateCalibration(u.history, engine.DefaultCalibrationConfig(), 0)
	return cal.ReviewTriggered
}

func clampProb(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
