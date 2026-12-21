package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/samuel-adekunle/episteme/internal/engine"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
	"google.golang.org/protobuf/encoding/prototext"
)

// UpdaterStats aggregates Monte Carlo metrics for one updater on one scenario.
type UpdaterStats struct {
	Updater        string    `json:"updater"`
	MeanBrier      float64   `json:"mean_brier"`
	MeanLogLoss    float64   `json:"mean_log_loss"`
	FinalMeanPred  float64   `json:"final_mean_pred"`
	AlarmRate      float64   `json:"alarm_rate"`
	MeanTimeDetect float64   `json:"mean_time_to_detect"`
	Trajectory     []float64 `json:"trajectory"`
}

// ScenarioResult holds benchmark outputs for a single SimScenario.
type ScenarioResult struct {
	ScenarioID          string         `json:"scenario_id"`
	Title               string         `json:"title"`
	Description         string         `json:"description"`
	Kind                string         `json:"kind"`
	Trials              int            `json:"trials"`
	Steps               int            `json:"steps"`
	TrueOutcomeSeries   []float64      `json:"true_outcome_series"`
	Stats               []UpdaterStats `json:"stats"`
	PrimaryMetricLabel  string         `json:"primary_metric_label"`
	AlarmIsFalsePositiv bool           `json:"alarm_is_false_positive"`
}

// LoadScenarios reads all *.textproto SimScenario files from dir sorted by filename.
func LoadScenarios(dir string) ([]*epistemev2pb.SimScenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read scenarios dir %s: %w", dir, err)
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".textproto") {
			continue
		}
		paths = append(paths, filepath.Join(dir, e.Name()))
	}
	sort.Strings(paths)

	out := make([]*epistemev2pb.SimScenario, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read scenario %s: %w", p, err)
		}
		var s epistemev2pb.SimScenario
		if err := prototext.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("parse scenario %s: %w", p, err)
		}
		out = append(out, &s)
	}
	return out, nil
}

type trialAccum struct {
	brierSum   float64
	logLossSum float64
	outcomeCnt int
	finalPred  float64
	alarmed    bool
	detectStep int
	traj       []float64
}

// RunScenario executes scenario.Trials deterministically in parallel across CPU workers.
func RunScenario(s *epistemev2pb.SimScenario) (ScenarioResult, error) {
	if s == nil {
		return ScenarioResult{}, fmt.Errorf("scenario is required")
	}
	trials := int(s.Trials)
	if trials <= 0 {
		trials = 200
	}
	steps := int(s.Steps)
	if steps <= 0 {
		steps = 20
	}

	protoUpdaters := NewUpdaters(s)
	numUpdaters := len(protoUpdaters)
	results := make([][]trialAccum, trials)

	workers := runtime.GOMAXPROCS(0)
	if workers > trials {
		workers = trials
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int, trials)
	for i := 0; i < trials; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tIdx := range jobs {
				rng := rand.New(rand.NewPCG(uint64(s.Seed)+uint64(tIdx)*1000003, 0x9e3779b97f4a7c15^uint64(tIdx)))
				updaters := NewUpdaters(s)
				acc := make([]trialAccum, numUpdaters)
				for u := range acc {
					acc[u].traj = make([]float64, steps)
					acc[u].detectStep = -1
				}

				for step := 1; step <= steps; step++ {
					ev := generateEvent(s, step, rng)
					for uIdx, up := range updaters {
						pBefore := up.Predict()
						if ev.HasOutcome {
							acc[uIdx].brierSum += engine.BrierScore(pBefore, ev.Outcome)
							acc[uIdx].logLossSum += engine.LogLossScore(pBefore, ev.Outcome)
							acc[uIdx].outcomeCnt++
						}
						fired := up.Update(ev)
						pAfter := up.Predict()
						acc[uIdx].traj[step-1] = pAfter
						acc[uIdx].finalPred = pAfter
						if fired && !acc[uIdx].alarmed {
							acc[uIdx].alarmed = true
							acc[uIdx].detectStep = step
						}
					}
				}
				results[tIdx] = acc
			}
		}()
	}
	wg.Wait()

	stats := make([]UpdaterStats, numUpdaters)
	for uIdx, up := range protoUpdaters {
		st := UpdaterStats{
			Updater:    up.Name(),
			Trajectory: make([]float64, steps),
		}
		totalOutcomes := 0
		alarmCount := 0
		detectSum := 0.0
		for tIdx := 0; tIdx < trials; tIdx++ {
			a := results[tIdx][uIdx]
			st.MeanBrier += a.brierSum
			st.MeanLogLoss += a.logLossSum
			totalOutcomes += a.outcomeCnt
			st.FinalMeanPred += a.finalPred
			if a.alarmed {
				alarmCount++
				detectSum += float64(a.detectStep)
			}
			for step := 0; step < steps; step++ {
				st.Trajectory[step] += a.traj[step]
			}
		}
		if totalOutcomes > 0 {
			st.MeanBrier /= float64(totalOutcomes)
			st.MeanLogLoss /= float64(totalOutcomes)
		}
		st.FinalMeanPred /= float64(trials)
		st.AlarmRate = float64(alarmCount) / float64(trials)
		if alarmCount > 0 {
			st.MeanTimeDetect = detectSum / float64(alarmCount)
		}
		for step := 0; step < steps; step++ {
			st.Trajectory[step] /= float64(trials)
		}
		stats[uIdx] = st
	}

	trueSeries := make([]float64, steps)
	for step := 1; step <= steps; step++ {
		if s.Kind == epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_REGIME_SHIFT && step > int(s.ShiftStep) {
			trueSeries[step-1] = s.PostShiftOutcomeProb
		} else {
			trueSeries[step-1] = s.TrueOutcomeProb
		}
	}

	label := "Detection Rate"
	isFP := false
	if s.Kind == epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_CALIBRATED_NULL {
		label = "False Alarm Rate (lower is better)"
		isFP = true
	}

	return ScenarioResult{
		ScenarioID:          s.Id,
		Title:               s.Title,
		Description:         s.Description,
		Kind:                s.Kind.String(),
		Trials:              trials,
		Steps:               steps,
		TrueOutcomeSeries:   trueSeries,
		Stats:               stats,
		PrimaryMetricLabel:  label,
		AlarmIsFalsePositiv: isFP,
	}, nil
}

func generateEvent(s *epistemev2pb.SimScenario, step int, rng *rand.Rand) SimEvent {
	bernoulli := func(p float64) int {
		if rng.Float64() < p {
			return 1
		}
		return 0
	}

	r := s.SourceAccuracy
	if r <= 0.5 || r >= 1.0 {
		r = 0.80
	}
	llr := math.Log(r / (1.0 - r))

	switch s.Kind {
	case epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_CALIBRATED_NULL:
		// Pure aleatoric variance around a well-calibrated prior with no directional bias.
		return SimEvent{
			Step:       step,
			Outcome:    bernoulli(s.TrueOutcomeProb),
			HasOutcome: true,
		}

	case epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_COORDINATED_SPOOFING:
		// Biased adversary floods self-serving reports claiming "true" while true outcome rate is low.
		return SimEvent{
			Step: step,
			Channel: &epistemev2pb.SignalChannel{
				Source: "spoofed_feed",
				Channel: &epistemev2pb.SignalChannel_BiasedSource{
					BiasedSource: &epistemev2pb.BiasedSourceSignal{
						ReportedHypothesisId:  "true",
						PreferredHypothesisId: "true",
						BaseAccuracy:          r,
						BiasRate:              s.AdversaryBias,
					},
				},
			},
			Direction:  +1,
			Weight:     llr,
			Outcome:    bernoulli(s.TrueOutcomeProb),
			HasOutcome: true,
		}

	case epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_COSTLY_SIGNAL:
		// Biased adversary admits "false" against their own interest; v2 preserves the full diagnostic likelihood ratio.
		return SimEvent{
			Step: step,
			Channel: &epistemev2pb.SignalChannel{
				Source: "counterparty_admission",
				Channel: &epistemev2pb.SignalChannel_BiasedSource{
					BiasedSource: &epistemev2pb.BiasedSourceSignal{
						ReportedHypothesisId:  "false",
						PreferredHypothesisId: "true",
						BaseAccuracy:          r,
						BiasRate:              s.AdversaryBias,
					},
				},
			},
			Direction:  -1,
			Weight:     llr,
			Outcome:    bernoulli(s.TrueOutcomeProb),
			HasOutcome: true,
		}

	case epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_HEAVY_TAILED_ANOMALIES:
		// Unexplained refuting anomalies arrive without a known causal failure mechanism.
		surprise := s.AnomalySurprise
		if surprise <= 0 || surprise > 1 {
			surprise = 0.90
		}
		floor := s.GlitchFloor
		if floor <= 0 || floor >= 1 {
			floor = 0.05
		}
		anomLLR := math.Log((floor + (1.0-floor)*0.5) / (floor + (1.0-floor)*(1.0-surprise)))
		return SimEvent{
			Step: step,
			Channel: &epistemev2pb.SignalChannel{
				Source: "unexplained_sensor_anomaly",
				Channel: &epistemev2pb.SignalChannel_NoisyAnomaly{
					NoisyAnomaly: &epistemev2pb.NoisyAnomalySignal{
						Surprise:    surprise,
						GlitchFloor: floor,
					},
				},
			},
			Direction:  -1,
			Weight:     anomLLR,
			Outcome:    bernoulli(s.TrueOutcomeProb),
			HasOutcome: true,
		}

	case epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_REGIME_SHIFT:
		pTrue := s.TrueOutcomeProb
		if step > int(s.ShiftStep) {
			pTrue = s.PostShiftOutcomeProb
		}
		y := bernoulli(pTrue)
		sigTrue := rng.Float64() < r
		if y == 0 {
			sigTrue = !sigTrue
		}
		target := "false"
		dir := -1
		if sigTrue {
			target = "true"
			dir = +1
		}
		return SimEvent{
			Step: step,
			Channel: &epistemev2pb.SignalChannel{
				Source: "market_signal",
				Channel: &epistemev2pb.SignalChannel_Direct{
					Direct: &epistemev2pb.DirectSignal{
						TargetHypothesisId: target,
						LogLikelihoodRatio: llr,
					},
				},
			},
			Direction:  dir,
			Weight:     llr,
			Outcome:    y,
			HasOutcome: true,
		}
	default:
		return SimEvent{
			Step:       step,
			Outcome:    bernoulli(s.TrueOutcomeProb),
			HasOutcome: true,
		}
	}
}
