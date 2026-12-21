package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/samuel-adekunle/episteme/internal/engine"
	"github.com/samuel-adekunle/episteme/internal/ledger"
	"github.com/samuel-adekunle/episteme/internal/report"
	"github.com/samuel-adekunle/episteme/internal/sim"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
	"google.golang.org/protobuf/encoding/prototext"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func defaultLedgerDir() string {
	if env := strings.TrimSpace(os.Getenv("EPISTEME_DIR")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".episteme"
	}
	return filepath.Join(home, ".local", "share", "episteme")
}

func newID(prefix string) string {
	var raw [4]byte
	_, _ = rand.Read(raw[:])
	return fmt.Sprintf("%s-%s-%s", prefix, time.Now().UTC().Format("20060102T150405"), hex.EncodeToString(raw[:]))
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func run(args []string) error {
	global := flag.NewFlagSet("episteme", flag.ContinueOnError)
	ledgerDir := global.String("ledger", defaultLedgerDir(), "path to episteme ledger directory")
	global.Usage = printUsage
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	rest := global.Args()
	if len(rest) == 0 {
		printUsage()
		return nil
	}

	store := ledger.NewStore(*ledgerDir)
	cmd := rest[0]
	cmdArgs := rest[1:]

	switch cmd {
	case "init":
		if err := store.Init(); err != nil {
			return err
		}
		fmt.Printf("initialized ledger at %s\n", store.Dir)
		return nil
	case "belief":
		return cmdBelief(store, cmdArgs)
	case "signal":
		return cmdSignal(store, cmdArgs)
	case "predict":
		return cmdPredict(store, cmdArgs)
	case "resolve":
		return cmdResolve(store, cmdArgs)
	case "commitment":
		return cmdCommitment(store, cmdArgs)
	case "action":
		return cmdAction(store, cmdArgs)
	case "tension":
		return cmdTension(store, cmdArgs)
	case "audit":
		return cmdAudit(store, cmdArgs)
	case "export":
		return cmdExport(store, cmdArgs)
	case "sim":
		return cmdSim(cmdArgs)
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (run 'episteme --help')", cmd)
	}
}

func printUsage() {
	fmt.Println(`episteme - Constitution of Epistemic Fallibilism (v2) CLI

Usage:
  episteme [--ledger <dir>] <command> [args]

Commands:
  init                           Initialize ledger directory layout
  belief add|list|show           Register or inspect model beliefs (layer M)
  signal add                     Log direct, biased, anomaly, or raw evidence
  predict add|list               Pre-register forecasts capturing immutable p_before
  resolve                        Resolve a pre-registered forecast (true|false)
  commitment add|list|audit      Add, list, or audit strict typed commitments (layer C)
  action switch                  Record an R2 action switch for a belief policy
  tension resolve                Log explicit R1 resolution for a C <-> M tension
  audit [--fail-on-dirty]        Run full A2/A4/A5/A6/R2 audit
  export                         Export ledger to --html and/or --markdown
  sim                            Run 5-scenario Monte Carlo benchmark`)
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdBelief(store *ledger.Store, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: episteme belief <add|list|show>")
	}
	sub := args[0]
	subArgs := args[1:]
	switch sub {
	case "add":
		fs := flag.NewFlagSet("belief add", flag.ContinueOnError)
		file := fs.String("file", "", "path to BeliefSpec .textproto file")
		id := fs.String("id", "", "belief ID")
		title := fs.String("title", "", "belief title")
		fals := fs.String("falsification", "", "falsification criteria")
		prior := fs.Float64("prior", 0.50, "binary prior P(true) in (0, 1)")
		unknown := fs.Float64("unknown", engine.DefaultUnknownPrior, "prior mass on H_other (unknown)")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		var spec *epistemev2pb.BeliefSpec
		var err error
		if *file != "" {
			raw, readErr := os.ReadFile(*file)
			if readErr != nil {
				return readErr
			}
			spec = &epistemev2pb.BeliefSpec{}
			if err := prototext.Unmarshal(raw, spec); err != nil {
				return fmt.Errorf("parse BeliefSpec textproto: %w", err)
			}
		} else {
			if *id == "" || *title == "" || *fals == "" {
				return errors.New("belief add requires either --file or --id, --title, and --falsification")
			}
			spec, err = engine.DefaultBinaryBeliefSpec(*id, *title, *fals, *prior, *unknown)
			if err != nil {
				return err
			}
		}
		ev := &epistemev2pb.LedgerEvent{
			EventId:   newID("ev"),
			Timestamp: nowRFC3339(),
			Payload: &epistemev2pb.LedgerEvent_BeliefRegistered{
				BeliefRegistered: &epistemev2pb.BeliefRegistered{Spec: spec},
			},
		}
		if err := store.AppendEvent(ev); err != nil {
			return err
		}
		fmt.Printf("registered belief %s\n", spec.Id)
		return nil

	case "list":
		fs := flag.NewFlagSet("belief list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		snap, err := store.Load()
		if err != nil {
			return err
		}
		if *asJSON {
			type row struct {
				ID           string                   `json:"id"`
				Title        string                   `json:"title"`
				Probs        map[string]float64       `json:"probs"`
				MarginalPred float64                  `json:"marginal_pred"`
				Signals      int                      `json:"signals"`
				Calibration  engine.CalibrationReport `json:"calibration"`
				Action       *engine.ActionDecision   `json:"action,omitempty"`
			}
			var rows []row
			for _, id := range snap.BeliefOrder {
				b := snap.Beliefs[id]
				rows = append(rows, row{
					ID:           id,
					Title:        b.Spec.Title,
					Probs:        b.Probs,
					MarginalPred: b.MarginalPredictiveProb(),
					Signals:      b.SignalCount,
					Calibration:  engine.EvaluateCalibration(b.History, b.Spec.CalibrationConfig, b.UnknownMass()),
					Action:       engine.EvaluateActionPolicy(b),
				})
			}
			return writeJSON(rows)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tTITLE\tDISTRIBUTION\tP(Y=1)\tSIGNALS\tUNKNOWN")
		for _, id := range snap.BeliefOrder {
			b := snap.Beliefs[id]
			var parts []string
			for _, h := range b.Order {
				parts = append(parts, fmt.Sprintf("%s=%.1f%%", h, b.Probs[h]*100))
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%.1f%%\t%d\t%.1f%%\n",
				id, b.Spec.Title, strings.Join(parts, " "), b.MarginalPredictiveProb()*100, b.SignalCount, b.UnknownMass()*100)
		}
		return tw.Flush()

	case "show":
		fs := flag.NewFlagSet("belief show", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: episteme belief show [--json] <belief_id>")
		}
		id := fs.Arg(0)
		snap, err := store.Load()
		if err != nil {
			return err
		}
		b, ok := snap.Beliefs[id]
		if !ok {
			return fmt.Errorf("belief %q not found", id)
		}
		cal := engine.EvaluateCalibration(b.History, b.Spec.CalibrationConfig, b.UnknownMass())
		dec := engine.EvaluateActionPolicy(b)
		if *asJSON {
			return writeJSON(map[string]any{
				"id":            id,
				"title":         b.Spec.Title,
				"falsification": b.Spec.FalsificationCriteria,
				"probs":         b.Probs,
				"marginal_pred": b.MarginalPredictiveProb(),
				"calibration":   cal,
				"action":        dec,
			})
		}
		fmt.Printf("%s (%s)\n", b.Spec.Title, id)
		fmt.Printf("Falsification: %s\n", b.Spec.FalsificationCriteria)
		for _, h := range b.Order {
			fmt.Printf("  %-12s %.2f%%\n", h, b.Probs[h]*100)
		}
		fmt.Printf("Marginal P(Y=1): %.2f%%\n", b.MarginalPredictiveProb()*100)
		fmt.Printf("Calibration: samples=%d brier=%.4f bias_z=%.3f regret=%.4f review=%v\n",
			cal.SampleCount, cal.MeanBrier, cal.BiasZScore, cal.BaseRateRegret, cal.ReviewTriggered)
		if dec != nil {
			fmt.Printf("Action Policy: %s\n", dec.Explanation)
		}
		return nil
	default:
		return fmt.Errorf("unknown belief subcommand %q", sub)
	}
}

func cmdSignal(store *ledger.Store, args []string) error {
	if len(args) == 0 || args[0] != "add" {
		return errors.New("usage: episteme signal add --belief <id> --kind <direct|biased|anomaly|raw> ...")
	}
	fs := flag.NewFlagSet("signal add", flag.ContinueOnError)
	beliefID := fs.String("belief", "", "target belief ID")
	kind := fs.String("kind", "direct", "channel kind: direct, biased, anomaly, or raw")
	source := fs.String("source", "cli", "evidence source name")
	note := fs.String("note", "", "optional rationale/note")
	target := fs.String("target", "", "direct signal target hypothesis ID")
	llr := fs.Float64("llr", 0.0, "direct signal log-likelihood ratio")
	reported := fs.String("reported", "", "biased source reported hypothesis ID")
	preferred := fs.String("preferred", "", "biased source preferred hypothesis ID")
	accuracy := fs.Float64("accuracy", 0.80, "biased source base accuracy in (0.5, 1.0)")
	bias := fs.Float64("bias", 0.0, "biased source spin rate in [0.0, 1.0]")
	surprise := fs.Float64("surprise", 0.85, "anomaly surprise in [0.0, 1.0]")
	glitchFloor := fs.Float64("glitch-floor", 0.05, "anomaly glitch floor in (0.0, 1.0)")
	likelihoods := fs.String("likelihoods", "", "raw likelihood pairs (e.g. h1=0.8,h2=0.2,unknown=0.5)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *beliefID == "" {
		return errors.New("--belief is required")
	}
	ch := &epistemev2pb.SignalChannel{Source: *source, Note: *note}
	switch *kind {
	case "direct":
		if *target == "" {
			return errors.New("--target is required for direct signal")
		}
		ch.Channel = &epistemev2pb.SignalChannel_Direct{
			Direct: &epistemev2pb.DirectSignal{
				TargetHypothesisId: *target,
				LogLikelihoodRatio: *llr,
			},
		}
	case "biased":
		if *reported == "" || *preferred == "" {
			return errors.New("--reported and --preferred are required for biased signal")
		}
		ch.Channel = &epistemev2pb.SignalChannel_BiasedSource{
			BiasedSource: &epistemev2pb.BiasedSourceSignal{
				ReportedHypothesisId:  *reported,
				PreferredHypothesisId: *preferred,
				BaseAccuracy:          *accuracy,
				BiasRate:              *bias,
			},
		}
	case "anomaly":
		ch.Channel = &epistemev2pb.SignalChannel_NoisyAnomaly{
			NoisyAnomaly: &epistemev2pb.NoisyAnomalySignal{
				Surprise:    *surprise,
				GlitchFloor: *glitchFloor,
			},
		}
	case "raw":
		if strings.TrimSpace(*likelihoods) == "" {
			return errors.New("--likelihoods is required for raw signal (e.g. h1=0.8,h2=0.2,unknown=0.5)")
		}
		lmap := make(map[string]float64)
		for _, pair := range strings.Split(*likelihoods, ",") {
			p := strings.TrimSpace(pair)
			if p == "" {
				continue
			}
			k, vStr, ok := strings.Cut(p, "=")
			k = strings.TrimSpace(k)
			if !ok || k == "" {
				return fmt.Errorf("invalid --likelihoods entry %q (expected key=value)", pair)
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(vStr), 64)
			if err != nil {
				return fmt.Errorf("invalid likelihood value for %q: %w", k, err)
			}
			lmap[k] = v
		}
		ch.Channel = &epistemev2pb.SignalChannel_RawLikelihoods{
			RawLikelihoods: &epistemev2pb.RawLikelihoodsSignal{
				Likelihoods: lmap,
			},
		}
	default:
		return fmt.Errorf("unsupported signal kind %q", *kind)
	}

	ev := &epistemev2pb.LedgerEvent{
		EventId:   newID("ev"),
		Timestamp: nowRFC3339(),
		Payload: &epistemev2pb.LedgerEvent_SignalObserved{
			SignalObserved: &epistemev2pb.SignalObserved{
				BeliefId: *beliefID,
				Signal:   ch,
			},
		},
	}
	if err := store.AppendEvent(ev); err != nil {
		return err
	}
	snap, err := store.Load()
	if err != nil {
		return err
	}
	b := snap.Beliefs[*beliefID]
	fmt.Printf("updated %s (P(Y=1)=%.2f%%, unknown=%.2f%%)\n", *beliefID, b.MarginalPredictiveProb()*100, b.UnknownMass()*100)
	if dec := engine.EvaluateActionPolicy(b); dec != nil && dec.ShouldSwitch {
		fmt.Printf("ACTION SWITCH RECOMMENDED: %s\n", dec.Explanation)
	}
	if b.UnknownThresholdExceeded() {
		fmt.Printf("UNKNOWN MASS ALERT: H_other %.1f%% > %.1f%%\n", b.UnknownMass()*100, b.Spec.CalibrationConfig.UnknownMassThreshold*100)
	}
	return nil
}

func cmdPredict(store *ledger.Store, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: episteme predict <add|list>")
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("predict add", flag.ContinueOnError)
		id := fs.String("id", "", "optional prediction ID")
		beliefID := fs.String("belief", "", "belief ID")
		statement := fs.String("statement", "", "pre-registered forecast statement")
		due := fs.String("due", "", "target resolution date (YYYY-MM-DD)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *beliefID == "" || *statement == "" {
			return errors.New("--belief and --statement are required")
		}
		snap, err := store.Load()
		if err != nil {
			return err
		}
		b, ok := snap.Beliefs[*beliefID]
		if !ok {
			return fmt.Errorf("belief %q not found", *beliefID)
		}
		predID := *id
		if predID == "" {
			predID = newID("pred")
		}
		pBefore := b.MarginalPredictiveProb()
		ev := &epistemev2pb.LedgerEvent{
			EventId:   newID("ev"),
			Timestamp: nowRFC3339(),
			Payload: &epistemev2pb.LedgerEvent_PredictionLogged{
				PredictionLogged: &epistemev2pb.PredictionLogged{
					PredictionId: predID,
					BeliefId:     *beliefID,
					Statement:    *statement,
					PBefore:      pBefore,
					DueAt:        *due,
				},
			},
		}
		if err := store.AppendEvent(ev); err != nil {
			return err
		}
		fmt.Printf("logged prediction %s with immutable p_before=%.4f\n", predID, pBefore)
		return nil

	case "list":
		fs := flag.NewFlagSet("predict list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		snap, err := store.Load()
		if err != nil {
			return err
		}
		all := append(append([]*ledger.Prediction{}, snap.OpenPredictions...), snap.ResolvedPredictions...)
		if *asJSON {
			return writeJSON(all)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tBELIEF\tP_BEFORE\tOUTCOME\tBRIER\tSTATEMENT")
		for _, p := range all {
			outStr := "open"
			brierStr := "-"
			if p.Resolved {
				outStr = strconv.Itoa(p.Outcome)
				brierStr = fmt.Sprintf("%.4f", p.Brier)
			}
			fmt.Fprintf(tw, "%s\t%s\t%.3f\t%s\t%s\t%s\n", p.PredictionID, p.BeliefID, p.PBefore, outStr, brierStr, p.Statement)
		}
		return tw.Flush()
	default:
		return fmt.Errorf("unknown predict subcommand %q", args[0])
	}
}

func cmdResolve(store *ledger.Store, args []string) error {
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	id := fs.String("id", "", "prediction ID")
	outcomeStr := fs.String("outcome", "", "true or false")
	note := fs.String("note", "", "resolution note")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *outcomeStr == "" {
		return errors.New("usage: episteme resolve --id <pred_id> --outcome <true|false>")
	}
	var outcome epistemev2pb.Outcome
	switch strings.ToLower(strings.TrimSpace(*outcomeStr)) {
	case "true", "1", "yes":
		outcome = epistemev2pb.Outcome_OUTCOME_TRUE
	case "false", "0", "no":
		outcome = epistemev2pb.Outcome_OUTCOME_FALSE
	default:
		return fmt.Errorf("invalid outcome %q (expected true or false)", *outcomeStr)
	}
	ev := &epistemev2pb.LedgerEvent{
		EventId:   newID("ev"),
		Timestamp: nowRFC3339(),
		Payload: &epistemev2pb.LedgerEvent_OutcomeResolved{
			OutcomeResolved: &epistemev2pb.OutcomeResolved{
				PredictionId: *id,
				Outcome:      outcome,
				Note:         *note,
			},
		},
	}
	if err := store.AppendEvent(ev); err != nil {
		return err
	}
	snap, err := store.Load()
	if err != nil {
		return err
	}
	p := snap.Predictions[*id]
	b := snap.Beliefs[p.BeliefID]
	cal := engine.EvaluateCalibration(b.History, b.Spec.CalibrationConfig, b.UnknownMass())
	fmt.Printf("resolved %s -> %d (p_before=%.3f brier=%.4f log_loss=%.4f review=%v)\n",
		*id, p.Outcome, p.PBefore, p.Brier, p.LogLoss, cal.ReviewTriggered)
	return nil
}

func cmdCommitment(store *ledger.Store, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: episteme commitment <add|list|audit>")
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("commitment add", flag.ContinueOnError)
		file := fs.String("file", "", "path to Commitment .textproto file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file == "" {
			return errors.New("--file <commitment.textproto> is required")
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		var c epistemev2pb.Commitment
		if err := prototext.Unmarshal(raw, &c); err != nil {
			return fmt.Errorf("parse commitment textproto: %w", err)
		}
		if err := store.SaveCommitment(&c); err != nil {
			return err
		}
		fmt.Printf("saved commitment %s\n", c.Id)
		return nil

	case "list":
		fs := flag.NewFlagSet("commitment list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		snap, err := store.Load()
		if err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(snap.Commitments)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tKIND\tTITLE\tDEPS")
		for _, c := range snap.Commitments {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", c.Id, c.Kind.String(), c.Title, len(c.Dependencies))
		}
		return tw.Flush()
	case "audit":
		fs := flag.NewFlagSet("commitment audit", flag.ContinueOnError)
		id := fs.String("id", "", "commitment ID")
		passedStr := fs.String("passed", "", "true or false")
		counterexample := fs.String("counterexample", "", "counterexample attempted")
		note := fs.String("note", "", "audit note")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *id == "" || *passedStr == "" {
			return errors.New("usage: episteme commitment audit --id <id> --passed <true|false> [--counterexample <text>] [--note <text>]")
		}
		var passed bool
		switch strings.ToLower(strings.TrimSpace(*passedStr)) {
		case "true", "1", "yes":
			passed = true
		case "false", "0", "no":
			passed = false
		default:
			return fmt.Errorf("invalid --passed value %q (expected true or false)", *passedStr)
		}
		ev := &epistemev2pb.LedgerEvent{
			EventId:   newID("ev"),
			Timestamp: nowRFC3339(),
			Payload: &epistemev2pb.LedgerEvent_AuditRecorded{
				AuditRecorded: &epistemev2pb.AuditRecorded{
					CommitmentId:            *id,
					CounterexampleAttempted: *counterexample,
					Passed:                  passed,
					Note:                    *note,
				},
			},
		}
		if err := store.AppendEvent(ev); err != nil {
			return err
		}
		fmt.Printf("recorded audit for %s (passed=%v)\n", *id, passed)
		return nil
	default:
		return fmt.Errorf("unknown commitment subcommand %q", args[0])
	}
}

func cmdAction(store *ledger.Store, args []string) error {
	if len(args) == 0 || args[0] != "switch" {
		return errors.New("usage: episteme action switch --belief <id> --to <action_id> [--reason <text>]")
	}
	fs := flag.NewFlagSet("action switch", flag.ContinueOnError)
	beliefID := fs.String("belief", "", "belief ID")
	toAction := fs.String("to", "", "target action ID")
	reason := fs.String("reason", "", "optional reason for switch")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *beliefID == "" || *toAction == "" {
		return errors.New("usage: episteme action switch --belief <id> --to <action_id> [--reason <text>]")
	}
	ev := &epistemev2pb.LedgerEvent{
		EventId:   newID("ev"),
		Timestamp: nowRFC3339(),
		Payload: &epistemev2pb.LedgerEvent_ActionSwitched{
			ActionSwitched: &epistemev2pb.ActionSwitched{
				BeliefId:    *beliefID,
				NewActionId: *toAction,
				Note:        *reason,
			},
		},
	}
	if err := store.AppendEvent(ev); err != nil {
		return err
	}
	fmt.Printf("switched action for %s -> %s\n", *beliefID, *toAction)
	return nil
}

func cmdTension(store *ledger.Store, args []string) error {
	if len(args) == 0 || args[0] != "resolve" {
		return errors.New("usage: episteme tension resolve --commitment <id> --belief <id> --resolution <narrow|revise|pay_moral_cost|suspend> --rationale <text>")
	}
	fs := flag.NewFlagSet("tension resolve", flag.ContinueOnError)
	commID := fs.String("commitment", "", "commitment ID")
	beliefID := fs.String("belief", "", "belief ID")
	resStr := fs.String("resolution", "", "narrow, revise, pay_moral_cost, or suspend")
	rationale := fs.String("rationale", "", "explicit rationale")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *commID == "" || *beliefID == "" || *resStr == "" {
		return errors.New("--commitment, --belief, and --resolution are required")
	}
	var rk epistemev2pb.TensionResolutionKind
	switch strings.ToLower(*resStr) {
	case "narrow", "narrow_commitment":
		rk = epistemev2pb.TensionResolutionKind_TENSION_RESOLUTION_KIND_NARROW_COMMITMENT
	case "revise", "revise_model":
		rk = epistemev2pb.TensionResolutionKind_TENSION_RESOLUTION_KIND_REVISE_MODEL
	case "pay_moral_cost":
		rk = epistemev2pb.TensionResolutionKind_TENSION_RESOLUTION_KIND_PAY_MORAL_COST
	case "suspend", "suspend_commitment":
		rk = epistemev2pb.TensionResolutionKind_TENSION_RESOLUTION_KIND_SUSPEND_COMMITMENT
	default:
		return fmt.Errorf("invalid resolution %q", *resStr)
	}
	ev := &epistemev2pb.LedgerEvent{
		EventId:   newID("ev"),
		Timestamp: nowRFC3339(),
		Payload: &epistemev2pb.LedgerEvent_TensionResolved{
			TensionResolved: &epistemev2pb.TensionResolved{
				CommitmentId: *commID,
				BeliefId:     *beliefID,
				Resolution:   rk,
				Rationale:    *rationale,
			},
		},
	}
	if err := store.AppendEvent(ev); err != nil {
		return err
	}
	fmt.Printf("resolved tension %s <-> %s via %s\n", *commID, *beliefID, rk.String())
	return nil
}

func cmdAudit(store *ledger.Store, args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	failOnDirty := fs.Bool("fail-on-dirty", false, "exit non-zero when audit is not clean")
	if err := fs.Parse(args); err != nil {
		return err
	}
	snap, err := store.Load()
	if err != nil {
		return err
	}
	rep := snap.AuditReport
	if *asJSON {
		if err := writeJSON(rep); err != nil {
			return err
		}
		if *failOnDirty && !rep.Clean {
			return errors.New("audit reported open findings")
		}
		return nil
	}
	fmt.Printf("Audit clean: %v (beliefs=%d commitments=%d events=%d)\n", rep.Clean, len(snap.BeliefOrder), len(snap.Commitments), snap.EventCount)
	for _, t := range rep.OpenTensions {
		fmt.Printf("  [TENSION] %s vs %s[%s]: live %.1f%% < min %.1f%%\n",
			t.CommitmentID, t.BeliefID, t.RequiredHypothesisID, t.CurrentProbability*100, t.MinProbability*100)
	}
	for _, oa := range rep.OverdueAudits {
		fmt.Printf("  [AUDIT DUE] %s (%s): %s\n", oa.CommitmentID, oa.CommitmentTitle, oa.CounterexampleTest)
	}
	for _, ca := range rep.CalibrationAlerts {
		fmt.Printf("  [CALIBRATION] %s: reasons=%s bias_z=%.3f regret=%.4f\n",
			ca.BeliefID, strings.Join(ca.Report.Reasons, ","), ca.Report.BiasZScore, ca.Report.BaseRateRegret)
	}
	for _, ua := range rep.UnknownMassAlerts {
		fmt.Printf("  [UNKNOWN MASS] %s: %.1f%% > %.1f%%\n", ua.BeliefID, ua.UnknownMass*100, ua.Threshold*100)
	}
	for _, sw := range rep.ActionSwitchTriggers {
		fmt.Printf("  [ACTION SWITCH] %s: %s\n", sw.BeliefID, sw.Explanation)
	}
	if *failOnDirty && !rep.Clean {
		return errors.New("audit reported open findings")
	}
	return nil
}

func cmdExport(store *ledger.Store, args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	htmlPath := fs.String("html", "", "write standalone HTML dashboard to path")
	mdPath := fs.String("markdown", "", "write Markdown report to path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *htmlPath == "" && *mdPath == "" {
		return errors.New("specify at least one of --html or --markdown")
	}
	snap, err := store.Load()
	if err != nil {
		return err
	}
	if *htmlPath != "" {
		if err := writeFile(*htmlPath, func(f *os.File) error {
			return report.RenderLedgerHTML(f, snap)
		}); err != nil {
			return err
		}
		fmt.Printf("wrote HTML dashboard: %s\n", *htmlPath)
	}
	if *mdPath != "" {
		if err := writeFile(*mdPath, func(f *os.File) error {
			return report.RenderLedgerMarkdown(f, snap)
		}); err != nil {
			return err
		}
		fmt.Printf("wrote Markdown export: %s\n", *mdPath)
	}
	return nil
}

func cmdSim(args []string) error {
	fs := flag.NewFlagSet("sim", flag.ContinueOnError)
	scenariosDir := fs.String("scenarios", "scenarios", "directory containing *.textproto SimScenario files")
	htmlPath := fs.String("html", "", "write standalone HTML benchmark report to path")
	mdPath := fs.String("markdown", "", "write Markdown benchmark summary to path")
	csvPath := fs.String("csv", "", "write raw benchmark CSV to path")
	asJSON := fs.Bool("json", false, "output JSON summary to stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}

	scenarios, err := sim.LoadScenarios(*scenariosDir)
	if err != nil {
		return err
	}
	if len(scenarios) == 0 {
		return fmt.Errorf("no *.textproto scenarios found in %s", *scenariosDir)
	}

	results := make([]sim.ScenarioResult, 0, len(scenarios))
	for _, sc := range scenarios {
		r, err := sim.RunScenario(sc)
		if err != nil {
			return err
		}
		results = append(results, r)
	}

	if *htmlPath != "" {
		if err := writeFile(*htmlPath, func(f *os.File) error {
			return report.RenderSimHTML(f, results)
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote HTML simulation report: %s\n", *htmlPath)
	}
	if *mdPath != "" {
		if err := writeFile(*mdPath, func(f *os.File) error {
			return report.RenderSimMarkdown(f, results)
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote Markdown simulation report: %s\n", *mdPath)
	}
	if *csvPath != "" {
		if err := writeFile(*csvPath, func(f *os.File) error {
			return report.RenderSimCSV(f, results)
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote CSV simulation report: %s\n", *csvPath)
	}

	if *asJSON {
		return writeJSON(results)
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	for _, r := range results {
		fmt.Printf("\n=== %s (%d trials x %d steps) ===\n", r.Title, r.Trials, r.Steps)
		fmt.Fprintln(tw, "UPDATER\tBRIER\tLOG_LOSS\tFINAL_PRED\tALARM_RATE\tMEAN_TTD")
		for _, st := range r.Stats {
			ttd := "-"
			if st.MeanTimeDetect > 0 {
				ttd = fmt.Sprintf("%.1f", st.MeanTimeDetect)
			}
			fmt.Fprintf(tw, "%s\t%.4f\t%.4f\t%.1f%%\t%.1f%%\t%s\n",
				st.Updater, st.MeanBrier, st.MeanLogLoss, st.FinalMeanPred*100, st.AlarmRate*100, ttd)
		}
		_ = tw.Flush()
	}
	return nil
}

func writeFile(path string, fn func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
