package report

import (
	"encoding/csv"
	"fmt"
	"io"

	"github.com/samuel-adekunle/episteme/internal/sim"
)

// RenderSimCSV writes simulation benchmark aggregates as CSV.
func RenderSimCSV(w io.Writer, results []sim.ScenarioResult) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"scenario_id", "kind", "trials", "steps", "updater",
		"mean_brier", "mean_log_loss", "final_mean_pred", "alarm_rate", "mean_time_to_detect",
	}); err != nil {
		return err
	}
	for _, r := range results {
		for _, st := range r.Stats {
			if err := cw.Write([]string{
				r.ScenarioID,
				r.Kind,
				fmt.Sprintf("%d", r.Trials),
				fmt.Sprintf("%d", r.Steps),
				st.Updater,
				fmt.Sprintf("%.6f", st.MeanBrier),
				fmt.Sprintf("%.6f", st.MeanLogLoss),
				fmt.Sprintf("%.6f", st.FinalMeanPred),
				fmt.Sprintf("%.6f", st.AlarmRate),
				fmt.Sprintf("%.4f", st.MeanTimeDetect),
			}); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}
