package ledger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/samuel-adekunle/episteme/internal/engine"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
)

// Prediction tracks a pre-registered forecast and its optional resolution.
type Prediction struct {
	PredictionID string     `json:"prediction_id"`
	BeliefID     string     `json:"belief_id"`
	Statement    string     `json:"statement"`
	PBefore      float64    `json:"p_before"`
	DueAt        string     `json:"due_at,omitempty"`
	LoggedAt     time.Time  `json:"logged_at"`
	Resolved     bool       `json:"resolved"`
	Outcome      int        `json:"outcome,omitempty"`
	Brier        float64    `json:"brier,omitempty"`
	LogLoss      float64    `json:"log_loss,omitempty"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
	Note         string     `json:"note,omitempty"`
}

// Snapshot is the fully replayed, validated state of a ledger directory.
type Snapshot struct {
	Dir                 string
	Beliefs             map[string]*engine.BeliefState
	BeliefOrder         []string
	Commitments         []*epistemev2pb.Commitment
	CommitmentByID      map[string]*epistemev2pb.Commitment
	Events              []*epistemev2pb.LedgerEvent
	Predictions         map[string]*Prediction
	OpenPredictions     []*Prediction
	ResolvedPredictions []*Prediction
	ResolvedTensions    map[string]engine.ResolvedTensionState
	LastAudits          map[string]engine.AuditEntry
	SeenEventIDs        map[string]bool
	AuditReport         engine.AuditReport
	EventCount          int
}

// Store manages the hybrid .textproto commitments + compacted ProtoJSONL events layout.
type Store struct {
	Dir string
}

// NewStore creates a Store bound to dir.
func NewStore(dir string) *Store {
	return &Store{Dir: dir}
}

// CommitmentsDir returns <dir>/commitments.
func (s *Store) CommitmentsDir() string {
	return filepath.Join(s.Dir, "commitments")
}

// EventsPath returns <dir>/events.pb.jsonl.
func (s *Store) EventsPath() string {
	return filepath.Join(s.Dir, "events.pb.jsonl")
}

// Init creates the ledger directory structure and an empty events.pb.jsonl if absent.
func (s *Store) Init() error {
	if err := os.MkdirAll(s.CommitmentsDir(), 0o755); err != nil {
		return fmt.Errorf("create commitments dir: %w", err)
	}
	f, err := os.OpenFile(s.EventsPath(), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("touch events file: %w", err)
	}
	return f.Close()
}

// MarshalEventJSONL encodes a LedgerEvent as deterministic compacted single-line ProtoJSON.
func MarshalEventJSONL(ev *epistemev2pb.LedgerEvent) ([]byte, error) {
	raw, err := (protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: false,
	}).Marshal(ev)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// Load replays events.pb.jsonl and parses commitments/*.textproto into a validated Snapshot.
func (s *Store) Load() (*Snapshot, error) {
	return s.LoadAt(time.Now().UTC())
}

// LoadAt replays the ledger and evaluates time-dependent audits against now.
func (s *Store) LoadAt(now time.Time) (*Snapshot, error) {
	snap := &Snapshot{
		Dir:              s.Dir,
		Beliefs:          make(map[string]*engine.BeliefState),
		CommitmentByID:   make(map[string]*epistemev2pb.Commitment),
		Predictions:      make(map[string]*Prediction),
		ResolvedTensions: make(map[string]engine.ResolvedTensionState),
		LastAudits:       make(map[string]engine.AuditEntry),
		SeenEventIDs:     make(map[string]bool),
	}

	commitments, err := s.loadCommitments()
	if err != nil {
		return nil, err
	}
	for _, c := range commitments {
		if _, dup := snap.CommitmentByID[c.Id]; dup {
			return nil, fmt.Errorf("duplicate commitment id %q", c.Id)
		}
		snap.CommitmentByID[c.Id] = c
		snap.Commitments = append(snap.Commitments, c)
	}

	if err := s.replayEvents(snap); err != nil {
		return nil, err
	}

	for _, c := range snap.Commitments {
		if err := engine.ValidateCommitment(c, snap.Beliefs); err != nil {
			return nil, fmt.Errorf("invalid commitment %q: %w", c.Id, err)
		}
	}

	sort.Strings(snap.BeliefOrder)
	for _, pred := range snap.Predictions {
		if pred.Resolved {
			snap.ResolvedPredictions = append(snap.ResolvedPredictions, pred)
		} else {
			snap.OpenPredictions = append(snap.OpenPredictions, pred)
		}
	}
	sort.Slice(snap.OpenPredictions, func(i, j int) bool {
		return snap.OpenPredictions[i].LoggedAt.Before(snap.OpenPredictions[j].LoggedAt)
	})
	sort.Slice(snap.ResolvedPredictions, func(i, j int) bool {
		return snap.ResolvedPredictions[i].LoggedAt.Before(snap.ResolvedPredictions[j].LoggedAt)
	})

	snap.AuditReport = engine.RunAudit(snap.Beliefs, snap.Commitments, snap.ResolvedTensions, snap.LastAudits, now)
	return snap, nil
}

// AppendEvent validates ev against the current replayed state before appending it to events.pb.jsonl.
func (s *Store) AppendEvent(ev *epistemev2pb.LedgerEvent) error {
	if ev == nil {
		return errors.New("event cannot be nil")
	}
	if err := s.Init(); err != nil {
		return err
	}
	snap, err := s.Load()
	if err != nil {
		return err
	}
	if err := applyEvent(snap, ev, snap.EventCount+1); err != nil {
		return err
	}
	line, err := MarshalEventJSONL(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	f, err := os.OpenFile(s.EventsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open events file for append: %w", err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("append event: %w", err)
	}
	return f.Close()
}

// SaveCommitment validates a commitment strictly against the live ledger and writes <id>.textproto.
func (s *Store) SaveCommitment(c *epistemev2pb.Commitment) error {
	if err := s.Init(); err != nil {
		return err
	}
	snap, err := s.Load()
	if err != nil {
		return err
	}
	if err := engine.ValidateCommitment(c, snap.Beliefs); err != nil {
		return err
	}
	out, err := (prototext.MarshalOptions{
		Multiline: true,
		Indent:    "  ",
	}).Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal commitment textproto: %w", err)
	}
	target := filepath.Join(s.CommitmentsDir(), safeFileStem(c.Id)+".textproto")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return fmt.Errorf("write temp commitment: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit commitment file: %w", err)
	}
	return nil
}

func (s *Store) loadCommitments() ([]*epistemev2pb.Commitment, error) {
	entries, err := os.ReadDir(s.CommitmentsDir())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read commitments dir: %w", err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".textproto") {
			continue
		}
		files = append(files, filepath.Join(s.CommitmentsDir(), e.Name()))
	}
	sort.Strings(files)

	out := make([]*epistemev2pb.Commitment, 0, len(files))
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read commitment %s: %w", path, err)
		}
		var c epistemev2pb.Commitment
		if err := prototext.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("parse commitment %s: %w", path, err)
		}
		out = append(out, &c)
	}
	return out, nil
}

func (s *Store) replayEvents(snap *Snapshot) error {
	f, err := os.Open(s.EventsPath())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open events file: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev epistemev2pb.LedgerEvent
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal([]byte(line), &ev); err != nil {
			return fmt.Errorf("events.pb.jsonl line %d: %w", lineNo, err)
		}
		seq := snap.EventCount + 1
		if err := applyEvent(snap, &ev, seq); err != nil {
			return fmt.Errorf("events.pb.jsonl line %d: %w", lineNo, err)
		}
		snap.Events = append(snap.Events, &ev)
		snap.EventCount = seq
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan events file: %w", err)
	}
	return nil
}

func applyEvent(snap *Snapshot, ev *epistemev2pb.LedgerEvent, seq int) error {
	if strings.TrimSpace(ev.EventId) == "" {
		return errors.New("event_id is required")
	}
	if snap.SeenEventIDs == nil {
		snap.SeenEventIDs = make(map[string]bool)
	}
	if snap.SeenEventIDs[ev.EventId] {
		return fmt.Errorf("duplicate event_id %q", ev.EventId)
	}
	ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
	if err != nil {
		return fmt.Errorf("invalid event timestamp %q: %w", ev.Timestamp, err)
	}
	ts = ts.UTC()

	switch p := ev.Payload.(type) {
	case *epistemev2pb.LedgerEvent_BeliefRegistered:
		if p.BeliefRegistered == nil || p.BeliefRegistered.Spec == nil {
			return errors.New("belief_registered.spec is required")
		}
		id := p.BeliefRegistered.Spec.Id
		if _, exists := snap.Beliefs[id]; exists {
			return fmt.Errorf("duplicate belief id %q", id)
		}
		state, err := engine.NewBeliefState(p.BeliefRegistered.Spec)
		if err != nil {
			return err
		}
		state.CreatedAt = ts
		state.LastUpdatedAt = ts
		state.LastEventSeq = seq
		snap.Beliefs[id] = state
		snap.BeliefOrder = append(snap.BeliefOrder, id)

	case *epistemev2pb.LedgerEvent_SignalObserved:
		if p.SignalObserved == nil {
			return errors.New("signal_observed payload is required")
		}
		b, ok := snap.Beliefs[p.SignalObserved.BeliefId]
		if !ok {
			return fmt.Errorf("signal_observed references unknown belief %q", p.SignalObserved.BeliefId)
		}
		if _, err := b.ApplyChannel(p.SignalObserved.Signal); err != nil {
			return err
		}
		b.LastUpdatedAt = ts
		b.LastEventSeq = seq

	case *epistemev2pb.LedgerEvent_PredictionLogged:
		pl := p.PredictionLogged
		if pl == nil {
			return errors.New("prediction_logged payload is required")
		}
		if strings.TrimSpace(pl.PredictionId) == "" {
			return errors.New("prediction_id is required")
		}
		if _, exists := snap.Predictions[pl.PredictionId]; exists {
			return fmt.Errorf("duplicate prediction_id %q", pl.PredictionId)
		}
		if _, ok := snap.Beliefs[pl.BeliefId]; !ok {
			return fmt.Errorf("prediction_logged references unknown belief %q", pl.BeliefId)
		}
		if math.IsNaN(pl.PBefore) || math.IsInf(pl.PBefore, 0) || pl.PBefore <= 0 || pl.PBefore >= 1 {
			return fmt.Errorf("prediction_logged p_before must be finite and in (0, 1), got %v", pl.PBefore)
		}
		snap.Predictions[pl.PredictionId] = &Prediction{
			PredictionID: pl.PredictionId,
			BeliefID:     pl.BeliefId,
			Statement:    pl.Statement,
			PBefore:      pl.PBefore,
			DueAt:        pl.DueAt,
			LoggedAt:     ts,
		}

	case *epistemev2pb.LedgerEvent_OutcomeResolved:
		or := p.OutcomeResolved
		if or == nil {
			return errors.New("outcome_resolved payload is required")
		}
		pred, ok := snap.Predictions[or.PredictionId]
		if !ok {
			return fmt.Errorf("outcome_resolved references unknown prediction %q", or.PredictionId)
		}
		if pred.Resolved {
			return fmt.Errorf("prediction %q is already resolved", or.PredictionId)
		}
		var y int
		switch or.Outcome {
		case epistemev2pb.Outcome_OUTCOME_FALSE:
			y = 0
		case epistemev2pb.Outcome_OUTCOME_TRUE:
			y = 1
		default:
			return fmt.Errorf("prediction %q: outcome must be OUTCOME_FALSE or OUTCOME_TRUE", or.PredictionId)
		}
		brier := engine.BrierScore(pred.PBefore, y)
		ll := engine.LogLossScore(pred.PBefore, y)
		pred.Resolved = true
		pred.Outcome = y
		pred.Brier = brier
		pred.LogLoss = ll
		t := ts
		pred.ResolvedAt = &t
		pred.Note = or.Note

		b := snap.Beliefs[pred.BeliefID]
		b.History = append(b.History, engine.ResolvedForecast{
			PredictionID: pred.PredictionID,
			BeliefID:     pred.BeliefID,
			Statement:    pred.Statement,
			PBefore:      pred.PBefore,
			Outcome:      y,
			Brier:        brier,
			LogLoss:      ll,
			ResolvedAt:   ts,
			Note:         or.Note,
		})

	case *epistemev2pb.LedgerEvent_TensionResolved:
		tr := p.TensionResolved
		if tr == nil {
			return errors.New("tension_resolved payload is required")
		}
		if tr.Resolution == epistemev2pb.TensionResolutionKind_TENSION_RESOLUTION_KIND_UNSPECIFIED {
			return errors.New("tension_resolved resolution kind is required")
		}
		if _, ok := snap.Beliefs[tr.BeliefId]; !ok {
			return fmt.Errorf("tension_resolved references unknown belief %q", tr.BeliefId)
		}
		if _, ok := snap.CommitmentByID[tr.CommitmentId]; !ok {
			return fmt.Errorf("tension_resolved references unknown commitment %q", tr.CommitmentId)
		}
		snap.ResolvedTensions[engine.TensionKey(tr.CommitmentId, tr.BeliefId)] = engine.ResolvedTensionState{
			EventSeq:   seq,
			Timestamp:  ts,
			Resolution: tr,
		}

	case *epistemev2pb.LedgerEvent_AuditRecorded:
		ar := p.AuditRecorded
		if ar == nil {
			return errors.New("audit_recorded payload is required")
		}
		if _, ok := snap.CommitmentByID[ar.CommitmentId]; !ok {
			return fmt.Errorf("audit_recorded references unknown commitment %q", ar.CommitmentId)
		}
		snap.LastAudits[ar.CommitmentId] = engine.AuditEntry{
			Timestamp: ts,
			Record:    ar,
		}

	case *epistemev2pb.LedgerEvent_ActionSwitched:
		as := p.ActionSwitched
		if as == nil {
			return errors.New("action_switched payload is required")
		}
		b, ok := snap.Beliefs[as.BeliefId]
		if !ok {
			return fmt.Errorf("action_switched references unknown belief %q", as.BeliefId)
		}
		if b.Spec.ActionPolicy == nil {
			return fmt.Errorf("belief %q has no action_policy configured", as.BeliefId)
		}
		found := false
		for _, a := range b.Spec.ActionPolicy.Actions {
			if a.ActionId == as.NewActionId {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("action %q not defined on belief %q", as.NewActionId, as.BeliefId)
		}
		b.CurrentActionID = as.NewActionId
		b.LastUpdatedAt = ts

	default:
		return fmt.Errorf("unsupported or missing event payload %T", p)
	}
	snap.SeenEventIDs[ev.EventId] = true
	return nil
}

func safeFileStem(id string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")
	return r.Replace(strings.TrimSpace(id))
}
