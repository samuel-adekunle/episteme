package report

import (
	"fmt"
	"html"
	"html/template"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/samuel-adekunle/episteme/internal/engine"
	"github.com/samuel-adekunle/episteme/internal/ledger"
	"github.com/samuel-adekunle/episteme/internal/sim"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

const sharedCSS = `
:root {
  --bg-light: #f6f7f9;
  --surface-light: #ffffff;
  --surface-muted-light: #eef1f5;
  --border-light: #d7dce3;
  --text-light: #161b22;
  --text-muted-light: #525d6d;
  --accent-light: #1f5eff;
  --ok-light: #127a44;
  --ok-bg-light: #e7f6ee;
  --warn-light: #9a5800;
  --warn-bg-light: #fff3df;
  --bad-light: #b42318;
  --bad-bg-light: #fdeceb;
  --unknown-light: #6d4aff;
  --scrollbar-track-light: #e6e9ef;
  --scrollbar-thumb-light: #667085;

  --bg-dark: #0e1116;
  --surface-dark: #161b22;
  --surface-muted-dark: #1f2630;
  --border-dark: #303946;
  --text-dark: #e6edf3;
  --text-muted-dark: #9aa5b5;
  --accent-dark: #6c9bff;
  --ok-dark: #56d38b;
  --ok-bg-dark: #122d1f;
  --warn-dark: #f2b44e;
  --warn-bg-dark: #34260e;
  --bad-dark: #ff7b72;
  --bad-bg-dark: #391616;
  --unknown-dark: #b197fc;
  --scrollbar-track-dark: #1f2630;
  --scrollbar-thumb-dark: #8b949e;

  --bg: var(--bg-light);
  --surface: var(--surface-light);
  --surface-muted: var(--surface-muted-light);
  --border: var(--border-light);
  --text: var(--text-light);
  --text-muted: var(--text-muted-light);
  --accent: var(--accent-light);
  --ok: var(--ok-light);
  --ok-bg: var(--ok-bg-light);
  --warn: var(--warn-light);
  --warn-bg: var(--warn-bg-light);
  --bad: var(--bad-light);
  --bad-bg: var(--bad-bg-light);
  --unknown: var(--unknown-light);
  --scrollbar-track: var(--scrollbar-track-light);
  --scrollbar-thumb: var(--scrollbar-thumb-light);

  color-scheme: light dark;
}

@media (prefers-color-scheme: dark) {
  :root {
    --bg: var(--bg-dark);
    --surface: var(--surface-dark);
    --surface-muted: var(--surface-muted-dark);
    --border: var(--border-dark);
    --text: var(--text-dark);
    --text-muted: var(--text-muted-dark);
    --accent: var(--accent-dark);
    --ok: var(--ok-dark);
    --ok-bg: var(--ok-bg-dark);
    --warn: var(--warn-dark);
    --warn-bg: var(--warn-bg-dark);
    --bad: var(--bad-dark);
    --bad-bg: var(--bad-bg-dark);
    --unknown: var(--unknown-dark);
    --scrollbar-track: var(--scrollbar-track-dark);
    --scrollbar-thumb: var(--scrollbar-thumb-dark);
  }
}

@supports (color: light-dark(white, black)) {
  :root {
    --bg: light-dark(var(--bg-light), var(--bg-dark));
    --surface: light-dark(var(--surface-light), var(--surface-dark));
    --surface-muted: light-dark(var(--surface-muted-light), var(--surface-muted-dark));
    --border: light-dark(var(--border-light), var(--border-dark));
    --text: light-dark(var(--text-light), var(--text-dark));
    --text-muted: light-dark(var(--text-muted-light), var(--text-muted-dark));
    --accent: light-dark(var(--accent-light), var(--accent-dark));
    --ok: light-dark(var(--ok-light), var(--ok-dark));
    --ok-bg: light-dark(var(--ok-bg-light), var(--ok-bg-dark));
    --warn: light-dark(var(--warn-light), var(--warn-dark));
    --warn-bg: light-dark(var(--warn-bg-light), var(--warn-bg-dark));
    --bad: light-dark(var(--bad-light), var(--bad-dark));
    --bad-bg: light-dark(var(--bad-bg-light), var(--bad-bg-dark));
    --unknown: light-dark(var(--unknown-light), var(--unknown-dark));
    --scrollbar-track: light-dark(var(--scrollbar-track-light), var(--scrollbar-track-dark));
    --scrollbar-thumb: light-dark(var(--scrollbar-thumb-light), var(--scrollbar-thumb-dark));
  }
}

:root {
  scrollbar-color: var(--scrollbar-thumb) var(--scrollbar-track);
  accent-color: var(--accent);
}

*, *::before, *::after { box-sizing: border-box; }

body {
  margin: 0;
  font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  background: var(--bg);
  color: var(--text);
  line-height: 1.5;
}

.container {
  max-width: 1180px;
  margin: 0 auto;
  padding: 2rem 1.25rem 4rem;
}

header.hero {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-end;
  gap: 1rem;
  border-bottom: 1px solid var(--border);
  padding-bottom: 1.25rem;
  margin-bottom: 1.75rem;
}

h1 { margin: 0; font-size: clamp(1.6rem, 2.5vw, 2.15rem); letter-spacing: -0.02em; }
h2 { margin: 2rem 0 0.75rem; font-size: 1.25rem; letter-spacing: -0.01em; }
h3 { margin: 0 0 0.5rem; font-size: 1.05rem; }
.subtitle { color: var(--text-muted); margin: 0.25rem 0 0; font-size: 0.95rem; }
.meta { color: var(--text-muted); font-size: 0.85rem; }

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
  gap: 0.9rem;
  margin-bottom: 1.5rem;
}

.kpi-card, .card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 1rem 1.15rem;
}

.kpi-label { font-size: 0.8rem; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.04em; }
.kpi-value { font-size: 1.75rem; font-weight: 700; margin-top: 0.2rem; font-variant-numeric: tabular-nums; }

.status-ok { color: var(--ok); }
.status-warn { color: var(--warn); }
.status-bad { color: var(--bad); }

.pill {
  display: inline-block;
  padding: 0.15rem 0.55rem;
  border-radius: 999px;
  font-size: 0.78rem;
  font-weight: 600;
  white-space: nowrap;
}
.pill-ok { color: var(--ok); background: var(--ok-bg); }
.pill-warn { color: var(--warn); background: var(--warn-bg); }
.pill-bad { color: var(--bad); background: var(--bad-bg); }
.pill-info { color: var(--accent); background: var(--surface-muted); }

.card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 1rem;
}

.simplex-bar {
  display: flex;
  height: 16px;
  border-radius: 8px;
  overflow: hidden;
  border: 1px solid var(--border);
  margin: 0.65rem 0;
  background: var(--surface-muted);
}

.seg-true { background: var(--ok); }
.seg-false { background: var(--bad); }
.seg-unknown { background: var(--unknown); }
.seg-other { background: var(--accent); }

.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 0.6rem 1rem;
  font-size: 0.84rem;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
}

.legend-dot {
  display: inline-block;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  margin-right: 0.35rem;
  vertical-align: middle;
}

.detail-row {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0.5rem 1rem;
  font-size: 0.86rem;
  padding-top: 0.5rem;
  margin-top: 0.5rem;
  border-top: 1px solid var(--border);
  font-variant-numeric: tabular-nums;
}

.muted { color: var(--text-muted); font-size: 0.88rem; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.84rem; }

.callout {
  border-left: 4px solid var(--warn);
  background: var(--warn-bg);
  color: var(--text);
  padding: 0.75rem 1rem;
  border-radius: 0 10px 10px 0;
  margin: 0.75rem 0;
  font-size: 0.9rem;
}
.callout-bad {
  border-left-color: var(--bad);
  background: var(--bad-bg);
}
.callout-ok {
  border-left-color: var(--ok);
  background: var(--ok-bg);
}

.table-wrapper {
  overflow: auto;
  max-inline-size: 100%;
  max-block-size: min(560px, 80vh);
  container-type: inline-size;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 12px;
}

table {
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
  font-size: 0.88rem;
  font-variant-numeric: tabular-nums;
}

caption {
  text-align: left;
  padding: 0.75rem 1rem 0.45rem;
  font-weight: 600;
  color: var(--text);
  caption-side: top;
}

thead {
  position: sticky;
  inset-block-start: 0;
  z-index: 2;
}

thead th {
  background: var(--surface-muted);
  color: var(--text);
  text-align: left;
  font-weight: 600;
  padding: 0.65rem 0.85rem;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}

tbody th {
  position: sticky;
  inset-inline-start: 0;
  background: var(--surface);
  text-align: left;
  font-weight: 600;
  padding: 0.65rem 0.85rem;
  border-bottom: 1px solid var(--border);
  z-index: 1;
}

tbody td {
  padding: 0.65rem 0.85rem;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}

tbody tr:last-child th,
tbody tr:last-child td { border-bottom: none; }

@container (width < 640px) {
  table, thead, tbody, tr, th, td { display: block; }
  thead { display: none; }
  tbody tr {
    margin: 0.75rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    overflow: hidden;
  }
  tbody th {
    position: sticky;
    inset-block-start: 0;
    z-index: 2;
    background: var(--surface-muted);
  }
  tbody td {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    border-bottom: 1px solid var(--border);
  }
  tbody td::before {
    content: attr(data-label) ": ";
    font-weight: 600;
    color: var(--text-muted);
    flex-shrink: 0;
  }
}

.chart-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 1rem;
  margin: 0.9rem 0 1.25rem;
}

.chart-card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 0.9rem 1rem;
}

.chart-card svg {
  display: block;
  width: 100%;
  height: auto;
}

.scenario-block {
  margin-bottom: 2.25rem;
  padding-top: 0.5rem;
  border-top: 1px solid var(--border);
}

footer {
  margin-top: 3rem;
  padding-top: 1rem;
  border-top: 1px solid var(--border);
  color: var(--text-muted);
  font-size: 0.82rem;
}
`

type ledgerBeliefView struct {
	ID            string
	Title         string
	Falsification string
	MarginalPred  float64
	UnknownMass   float64
	UnknownWarn   bool
	SignalCount   int
	Segments      []simplexSegView
	Calibration   engine.CalibrationReport
	Decision      *engine.ActionDecision
}

type simplexSegView struct {
	ID    string
	Label string
	Prob  float64
	Pct   float64
	Class string
}

type ledgerCommitmentView struct {
	ID                 string
	Title              string
	Kind               string
	Statement          string
	CounterexampleTest string
	ReviewCadenceDays  int32
	Deps               []ledgerDepView
	Overdue            bool
	LastAudited        string
}

type ledgerDepView struct {
	BeliefID     string
	HypothesisID string
	MinProb      float64
	CurrentProb  float64
	Breached     bool
}

type ledgerPageData struct {
	GeneratedAt   string
	LedgerDir     string
	EventCount    int
	Clean         bool
	BeliefCount   int
	CommitCount   int
	OpenTensionN  int
	CalAlertN     int
	SwitchAlertN  int
	OverdueAuditN int
	Beliefs       []ledgerBeliefView
	Commitments   []ledgerCommitmentView
	OpenTensions  []engine.OpenTension
	OverdueAudits []engine.OverdueAudit
	Predictions   []*ledger.Prediction
}

var ledgerTmpl = template.Must(template.New("ledger").Funcs(template.FuncMap{
	"pct": func(v float64) string { return fmt.Sprintf("%.1f%%", v*100) },
	"f3":  func(v float64) string { return fmt.Sprintf("%.3f", v) },
	"f4":  func(v float64) string { return fmt.Sprintf("%.4f", v) },
	"outcomeLabel": func(p *ledger.Prediction) string {
		if !p.Resolved {
			return "Open"
		}
		if p.Outcome == 1 {
			return "True (1)"
		}
		return "False (0)"
	},
	"join": func(xs []string) string { return strings.Join(xs, ", ") },
}).Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='8' fill='%231f5eff'/%3E%3Ctext x='16' y='22' text-anchor='middle' font-size='18' font-family='system-ui,sans-serif' font-weight='700' fill='white'%3EE%3C/text%3E%3C/svg%3E">
  <title>Episteme v2 Ledger Dashboard</title>
  <meta name="description" content="Episteme v2 belief ledger dashboard showing multi-hypothesis simplex states, calibration metrics, decoupled R2 action policies, commitments, and tensions.">
  <style>` + sharedCSS + `</style>
</head>
<body>
<div class="container">
  <header class="hero">
    <div>
      <h1>Episteme v2 Ledger Dashboard</h1>
      <p class="subtitle">Constitution of Epistemic Fallibilism (v2) live state, calibration, commitments, and tensions</p>
    </div>
    <div class="meta">
      <div>Generated: {{.GeneratedAt}}</div>
      <div class="mono">{{.LedgerDir}} ({{.EventCount}} events)</div>
    </div>
  </header>

  <section aria-label="Executive summary" class="kpi-grid">
    <div class="kpi-card">
      <div class="kpi-label">Audit Status</div>
      <div class="kpi-value {{if .Clean}}status-ok{{else}}status-bad{{end}}">{{if .Clean}}Clean{{else}}Action{{end}}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">Model Beliefs (M)</div>
      <div class="kpi-value">{{.BeliefCount}}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">Commitments (C)</div>
      <div class="kpi-value">{{.CommitCount}}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">Open Tensions</div>
      <div class="kpi-value {{if gt .OpenTensionN 0}}status-bad{{else}}status-ok{{end}}">{{.OpenTensionN}}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">Calibration Alerts</div>
      <div class="kpi-value {{if gt .CalAlertN 0}}status-warn{{else}}status-ok{{end}}">{{.CalAlertN}}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">Action Switches</div>
      <div class="kpi-value {{if gt .SwitchAlertN 0}}status-warn{{else}}status-ok{{end}}">{{.SwitchAlertN}}</div>
    </div>
  </section>

  {{if .OpenTensions}}
  <div class="callout callout-bad">
    <strong>Open C &lt;-&gt; M Tensions (A6/R1):</strong>
    {{range .OpenTensions}}
      <div>Commitment <span class="mono">{{.CommitmentID}}</span> requires <span class="mono">{{.BeliefID}}[{{.RequiredHypothesisID}}] &gt;= {{pct .MinProbability}}</span> (live: {{pct .CurrentProbability}}).</div>
    {{end}}
  </div>
  {{end}}

  {{if .OverdueAudits}}
  <div class="callout">
    <strong>Overdue Terminal Value Audits (A6):</strong>
    {{range .OverdueAudits}}
      <div><span class="mono">{{.CommitmentID}}</span> ({{.CommitmentTitle}}): {{.CounterexampleTest}}</div>
    {{end}}
  </div>
  {{end}}

  <h2>Empirical Model Beliefs (Layer M)</h2>
  {{if not .Beliefs}}
    <p class="muted">No beliefs registered yet.</p>
  {{else}}
  <div class="card-grid">
    {{range .Beliefs}}
    <article class="card">
      <div style="display:flex;justify-content:space-between;gap:0.75rem;align-items:flex-start;">
        <div>
          <h3>{{.Title}}</h3>
          <div class="mono muted">{{.ID}}</div>
        </div>
        {{if .Calibration.ReviewTriggered}}
          <span class="pill pill-bad">Review: {{join .Calibration.Reasons}}</span>
        {{else if .UnknownWarn}}
          <span class="pill pill-warn">Wrong Framing?</span>
        {{else}}
          <span class="pill pill-ok">Calibrated</span>
        {{end}}
      </div>

      <div class="simplex-bar" role="img" aria-label="Probability distribution for {{.Title}}">
        {{range .Segments}}
          <div class="{{.Class}}" style="width: {{printf "%.2f" .Pct}}%;" title="{{.Label}}: {{pct .Prob}}"></div>
        {{end}}
      </div>

      <div class="legend">
        {{range .Segments}}
          <span><span class="legend-dot {{.Class}}"></span>{{.Label}}: <strong>{{pct .Prob}}</strong></span>
        {{end}}
      </div>

      <div class="detail-row">
        <span>Forecast P(Y=1): <strong>{{pct .MarginalPred}}</strong></span>
        <span>Signals: <strong>{{.SignalCount}}</strong></span>
        <span>Resolved: <strong>{{.Calibration.SampleCount}}</strong></span>
      </div>

      {{if gt .Calibration.WindowCount 0}}
      <div class="detail-row">
        <span>Brier: <strong>{{f4 .Calibration.MeanBrier}}</strong></span>
        <span>Log-Loss: <strong>{{f4 .Calibration.MeanLogLoss}}</strong></span>
        <span>Bias Z: <strong>{{f3 .Calibration.BiasZScore}}</strong></span>
        <span>Regret: <strong>{{f4 .Calibration.BaseRateRegret}}</strong></span>
      </div>
      {{end}}

      <div class="detail-row">
        <span class="muted"><strong>Falsification:</strong> {{.Falsification}}</span>
      </div>

      {{if .Decision}}
      <div class="detail-row">
        <span>
          <strong>Action Policy (R2):</strong>
          {{if .Decision.ShouldSwitch}}
            <span class="pill pill-warn">Switch Recommended</span>
          {{else}}
            <span class="pill pill-info">Hold</span>
          {{end}}
          {{.Decision.Explanation}}
        </span>
      </div>
      {{end}}
    </article>
    {{end}}
  </div>
  {{end}}

  <h2>Commitments &amp; Anti-Smuggling Audit (Layer C)</h2>
  <div tabindex="0" role="region" aria-labelledby="commitments-caption" class="table-wrapper">
    <table>
      <caption id="commitments-caption">Typed Commitments (INSTRUMENTAL_RULE and TERMINAL_VALUE)</caption>
      <thead>
        <tr>
          <th>Commitment</th>
          <th>Kind</th>
          <th>Anchor / Counterexample Test</th>
          <th>Status</th>
        </tr>
      </thead>
      <tbody>
        {{range .Commitments}}
        <tr>
          <th scope="row">{{.Title}}<div class="mono muted">{{.ID}}</div></th>
          <td data-label="Kind"><span class="pill pill-info">{{.Kind}}</span></td>
          <td data-label="Anchor">
            <div>{{.Statement}}</div>
            {{if .Deps}}
              {{range .Deps}}
                <div class="mono muted">requires {{.BeliefID}}[{{.HypothesisID}}] &gt;= {{pct .MinProb}} (live {{pct .CurrentProb}})</div>
              {{end}}
            {{end}}
            {{if .CounterexampleTest}}
              <div class="muted"><strong>Test ({{.ReviewCadenceDays}}d):</strong> {{.CounterexampleTest}}</div>
            {{end}}
          </td>
          <td data-label="Status">
            {{if .Overdue}}
              <span class="pill pill-warn">Audit Due</span>
            {{else}}
              {{$breached := false}}
              {{range .Deps}}{{if .Breached}}{{$breached = true}}{{end}}{{end}}
              {{if $breached}}
                <span class="pill pill-bad">Tension</span>
              {{else}}
                <span class="pill pill-ok">Healthy</span>
              {{end}}
            {{end}}
            {{if .LastAudited}}<div class="muted">Last: {{.LastAudited}}</div>{{end}}
          </td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </div>

  <h2>Pre-Registered Predictions (Immutable p_before)</h2>
  <div tabindex="0" role="region" aria-labelledby="predictions-caption" class="table-wrapper">
    <table>
      <caption id="predictions-caption">Forecast Ledger (scored strictly against p_before)</caption>
      <thead>
        <tr>
          <th>Prediction</th>
          <th>Belief</th>
          <th>p_before</th>
          <th>Outcome</th>
          <th>Brier</th>
          <th>Log-Loss</th>
        </tr>
      </thead>
      <tbody>
        {{range .Predictions}}
        <tr>
          <th scope="row">{{.Statement}}<div class="mono muted">{{.PredictionID}}{{if .DueAt}} | due {{.DueAt}}{{end}}</div></th>
          <td data-label="Belief" class="mono">{{.BeliefID}}</td>
          <td data-label="p_before">{{pct .PBefore}}</td>
          <td data-label="Outcome">{{outcomeLabel .}}</td>
          <td data-label="Brier">{{if .Resolved}}{{f4 .Brier}}{{else}}-{{end}}</td>
          <td data-label="Log-Loss">{{if .Resolved}}{{f4 .LogLoss}}{{else}}-{{end}}</td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </div>

  <footer>
    Episteme v2 self-contained offline dashboard. Zero external scripts, fonts, or network requests.
  </footer>
</div>
</body>
</html>
`))

// RenderLedgerHTML renders a complete, offline-safe HTML dashboard for a ledger Snapshot.
func RenderLedgerHTML(w io.Writer, snap *ledger.Snapshot) error {
	data := ledgerPageData{
		GeneratedAt:   snap.AuditReport.GeneratedAt.Format("2006-01-02 15:04 UTC"),
		LedgerDir:     filepath.Base(snap.Dir),
		EventCount:    snap.EventCount,
		Clean:         snap.AuditReport.Clean,
		BeliefCount:   len(snap.BeliefOrder),
		CommitCount:   len(snap.Commitments),
		OpenTensionN:  len(snap.AuditReport.OpenTensions),
		CalAlertN:     len(snap.AuditReport.CalibrationAlerts),
		SwitchAlertN:  len(snap.AuditReport.ActionSwitchTriggers),
		OverdueAuditN: len(snap.AuditReport.OverdueAudits),
		OpenTensions:  snap.AuditReport.OpenTensions,
		OverdueAudits: snap.AuditReport.OverdueAudits,
	}

	for _, id := range snap.BeliefOrder {
		b := snap.Beliefs[id]
		segs := make([]simplexSegView, 0, len(b.Order))
		for _, h := range b.Spec.Hypotheses {
			p := b.Probs[h.Id]
			cls := "seg-other"
			switch {
			case h.IsUnknown:
				cls = "seg-unknown"
			case h.Id == "true":
				cls = "seg-true"
			case h.Id == "false":
				cls = "seg-false"
			}
			segs = append(segs, simplexSegView{
				ID:    h.Id,
				Label: h.Label,
				Prob:  p,
				Pct:   p * 100.0,
				Class: cls,
			})
		}
		data.Beliefs = append(data.Beliefs, ledgerBeliefView{
			ID:            id,
			Title:         b.Spec.Title,
			Falsification: b.Spec.FalsificationCriteria,
			MarginalPred:  b.MarginalPredictiveProb(),
			UnknownMass:   b.UnknownMass(),
			UnknownWarn:   b.UnknownThresholdExceeded(),
			SignalCount:   b.SignalCount,
			Segments:      segs,
			Calibration:   engine.EvaluateCalibration(b.History, b.Spec.CalibrationConfig, b.UnknownMass()),
			Decision:      engine.EvaluateActionPolicy(b),
		})
	}

	overdueSet := make(map[string]bool, len(snap.AuditReport.OverdueAudits))
	for _, oa := range snap.AuditReport.OverdueAudits {
		overdueSet[oa.CommitmentID] = true
	}
	for _, c := range snap.Commitments {
		kind := "INSTRUMENTAL_RULE"
		if c.Kind == epistemev2pb.CommitmentKind_COMMITMENT_KIND_TERMINAL_VALUE {
			kind = "TERMINAL_VALUE"
		}
		var deps []ledgerDepView
		for _, d := range c.Dependencies {
			curr := 0.0
			if b, ok := snap.Beliefs[d.BeliefId]; ok {
				curr = b.Probs[d.RequiredHypothesisId]
			}
			deps = append(deps, ledgerDepView{
				BeliefID:     d.BeliefId,
				HypothesisID: d.RequiredHypothesisId,
				MinProb:      d.MinProbability,
				CurrentProb:  curr,
				Breached:     curr < d.MinProbability,
			})
		}
		lastAud := ""
		if entry, ok := snap.LastAudits[c.Id]; ok {
			lastAud = entry.Timestamp.Format("2006-01-02")
		}
		data.Commitments = append(data.Commitments, ledgerCommitmentView{
			ID:                 c.Id,
			Title:              c.Title,
			Kind:               kind,
			Statement:          c.Statement,
			CounterexampleTest: c.CounterexampleTest,
			ReviewCadenceDays:  c.ReviewCadenceDays,
			Deps:               deps,
			Overdue:            overdueSet[c.Id],
			LastAudited:        lastAud,
		})
	}

	data.Predictions = append(data.Predictions, snap.OpenPredictions...)
	data.Predictions = append(data.Predictions, snap.ResolvedPredictions...)

	return ledgerTmpl.Execute(w, data)
}

type simScenarioView struct {
	Result         sim.ScenarioResult
	TrajectorySVG  template.HTML
	AlarmBarSVG    template.HTML
	BrierBarSVG    template.HTML
	V2SummaryBadge string
}

type simPageData struct {
	GeneratedAt string
	Scenarios   []simScenarioView
}

var simTmpl = template.Must(template.New("sim").Funcs(template.FuncMap{
	"pct": func(v float64) string { return fmt.Sprintf("%.1f%%", v*100) },
	"f4":  func(v float64) string { return fmt.Sprintf("%.4f", v) },
	"ttd": func(v float64) string {
		if v <= 0 {
			return "-"
		}
		return fmt.Sprintf("%.1f", v)
	},
}).Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='8' fill='%231f5eff'/%3E%3Ctext x='16' y='22' text-anchor='middle' font-size='18' font-family='system-ui,sans-serif' font-weight='700' fill='white'%3EE%3C/text%3E%3C/svg%3E">
  <title>Episteme v2 Adversarial Simulator Report</title>
  <meta name="description" content="Episteme v2 adversarial Monte Carlo simulator benchmark comparing the v2 Constitution against naive Bayes and dogmatic baselines.">
  <style>` + sharedCSS + `</style>
</head>
<body>
<div class="container">
  <header class="hero">
    <div>
      <h1>Episteme v2 Adversarial Simulator</h1>
      <p class="subtitle">Monte Carlo benchmark comparing v2 Constitution against Naive Bayes and Dogmatic baselines</p>
    </div>
    <div class="meta">
      <div>{{len .Scenarios}} scenarios</div>
      <div>All scores computed strictly on p_before</div>
    </div>
  </header>

  <div class="card" style="margin-bottom:1.5rem;">
    <div class="legend">
      <span><span class="legend-dot" style="background:#1f5eff;"></span><strong>v2_constitution</strong></span>
      <span><span class="legend-dot" style="background:#7c3aed;"></span>naive_bayes</span>
      <span><span class="legend-dot" style="background:#b42318;"></span>dogmatic</span>
      <span><span class="legend-dot" style="background:#667085;"></span>Ground truth outcome rate (dashed)</span>
    </div>
  </div>

  {{range .Scenarios}}
  <section class="scenario-block" aria-labelledby="hdr-{{.Result.ScenarioID}}">
    <div style="display:flex;flex-wrap:wrap;justify-content:space-between;align-items:baseline;gap:0.5rem;">
      <h2 id="hdr-{{.Result.ScenarioID}}" style="margin:0.5rem 0 0.25rem;">{{.Result.Title}}</h2>
      <span class="pill pill-info">{{.Result.Trials}} trials x {{.Result.Steps}} steps</span>
    </div>
    <p class="muted" style="margin:0.2rem 0 0.85rem;">{{.Result.Description}}</p>

    <div class="chart-grid">
      <div class="chart-card">
        <h3>Mean Predicted Probability Trajectory</h3>
        {{.TrajectorySVG}}
      </div>
      <div class="chart-card">
        <h3>{{.Result.PrimaryMetricLabel}}</h3>
        {{.AlarmBarSVG}}
      </div>
    </div>

    <div tabindex="0" role="region" aria-labelledby="cap-{{.Result.ScenarioID}}" class="table-wrapper">
      <table>
        <caption id="cap-{{.Result.ScenarioID}}">{{.Result.Title}} metrics</caption>
        <thead>
          <tr>
            <th>Updater</th>
            <th>Mean Brier</th>
            <th>Mean Log-Loss</th>
            <th>Final Mean Pred</th>
            <th>Alarm / Detect Rate</th>
            <th>Mean Time to Detect</th>
          </tr>
        </thead>
        <tbody>
          {{range .Result.Stats}}
          <tr>
            <th scope="row" class="mono">{{.Updater}}</th>
            <td data-label="Mean Brier">{{f4 .MeanBrier}}</td>
            <td data-label="Mean Log-Loss">{{f4 .MeanLogLoss}}</td>
            <td data-label="Final Mean Pred">{{pct .FinalMeanPred}}</td>
            <td data-label="Alarm Rate">{{pct .AlarmRate}}</td>
            <td data-label="Time to Detect">{{ttd .MeanTimeDetect}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
    </div>
  </section>
  {{end}}

  <footer>
    Episteme v2 self-contained offline simulation report. Zero external scripts, fonts, or network requests.
  </footer>
</div>
</body>
</html>
`))

// RenderSimHTML renders a standalone HTML benchmark report with inline SVG charts.
func RenderSimHTML(w io.Writer, results []sim.ScenarioResult) error {
	data := simPageData{
		Scenarios: make([]simScenarioView, 0, len(results)),
	}
	for _, r := range results {
		data.Scenarios = append(data.Scenarios, simScenarioView{
			Result:        r,
			TrajectorySVG: template.HTML(buildTrajectorySVG(r)),
			AlarmBarSVG:   template.HTML(buildAlarmBarSVG(r)),
		})
	}
	return simTmpl.Execute(w, data)
}

func updaterColor(name string) string {
	switch name {
	case "v2_constitution":
		return "#1f5eff"
	case "naive_bayes":
		return "#7c3aed"
	case "dogmatic":
		return "#b42318"
	default:
		return "#667085"
	}
}

func buildTrajectorySVG(r sim.ScenarioResult) string {
	const (
		w     = 520.0
		h     = 220.0
		padL  = 42.0
		padR  = 14.0
		padT  = 14.0
		padB  = 28.0
		plotW = w - padL - padR
		plotH = h - padT - padB
	)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.0f %.0f" role="img" aria-label="Probability trajectory chart">`, w, h)
	for _, tick := range []float64{0.0, 0.25, 0.50, 0.75, 1.0} {
		y := padT + (1.0-tick)*plotH
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="currentColor" stroke-opacity="0.14"/>`, padL, y, w-padR, y)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="10" fill="currentColor" fill-opacity="0.65">%.2f</text>`, padL-6, y+3, tick)
	}
	xFor := func(i, n int) float64 {
		if n <= 1 {
			return padL
		}
		return padL + (float64(i)/float64(n-1))*plotW
	}
	yFor := func(v float64) float64 {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		return padT + (1.0-v)*plotH
	}

	if len(r.TrueOutcomeSeries) > 0 {
		var pts strings.Builder
		for i, v := range r.TrueOutcomeSeries {
			fmt.Fprintf(&pts, "%.1f,%.1f ", xFor(i, len(r.TrueOutcomeSeries)), yFor(v))
		}
		fmt.Fprintf(&b, `<polyline fill="none" stroke="currentColor" stroke-opacity="0.55" stroke-width="2" stroke-dasharray="5 4" points="%s"/>`, strings.TrimSpace(pts.String()))
	}

	for _, st := range r.Stats {
		if len(st.Trajectory) == 0 {
			continue
		}
		var pts strings.Builder
		for i, v := range st.Trajectory {
			fmt.Fprintf(&pts, "%.1f,%.1f ", xFor(i, len(st.Trajectory)), yFor(v))
		}
		sw := "2"
		if st.Updater == "v2_constitution" {
			sw = "3"
		}
		fmt.Fprintf(&b, `<polyline fill="none" stroke="%s" stroke-width="%s" stroke-linejoin="round" points="%s"/>`, updaterColor(st.Updater), sw, strings.TrimSpace(pts.String()))
	}

	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="10" fill="currentColor" fill-opacity="0.65">Step 1</text>`, padL, h-8)
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="10" fill="currentColor" fill-opacity="0.65">Step %d</text>`, w-padR, h-8, r.Steps)
	b.WriteString(`</svg>`)
	return b.String()
}

func buildAlarmBarSVG(r sim.ScenarioResult) string {
	const (
		w     = 520.0
		padL  = 130.0
		padR  = 52.0
		padT  = 20.0
		barH  = 28.0
		gap   = 18.0
		plotW = w - padL - padR
	)
	h := padT + float64(len(r.Stats))*(barH+gap) + 28.0
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.0f %.0f" role="img" aria-label="Alarm or detection rate chart">`, w, h)
	for _, tick := range []float64{0.0, 0.5, 1.0} {
		x := padL + tick*plotW
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="currentColor" stroke-opacity="0.14"/>`, x, padT-6, x, h-24)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="middle" font-size="10" fill="currentColor" fill-opacity="0.65">%.0f%%</text>`, x, h-8, tick*100)
	}
	for i, st := range r.Stats {
		y := padT + float64(i)*(barH+gap)
		val := math.Max(0, math.Min(1, st.AlarmRate))
		bw := val * plotW
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="11" fill="currentColor">%s</text>`, padL-10, y+barH*0.64, html.EscapeString(st.Updater))
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="currentColor" fill-opacity="0.08"/>`, padL, y, plotW, barH)
		if bw > 0 {
			fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="%s"/>`, padL, y, bw, barH, updaterColor(st.Updater))
		}
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="11" font-weight="600" fill="currentColor">%.1f%%</text>`, padL+plotW+8, y+barH*0.64, val*100)
	}
	b.WriteString(`</svg>`)
	return b.String()
}
