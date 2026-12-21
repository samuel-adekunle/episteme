package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/samuel-adekunle/episteme/internal/engine"
	"github.com/samuel-adekunle/episteme/internal/ledger"
	"github.com/samuel-adekunle/episteme/internal/sim"
	epistemev2pb "github.com/samuel-adekunle/episteme/proto/episteme/v2"
)

func TestRenderLedgerHTMLSafetyAndResponsiveMarkup(t *testing.T) {
	dir := t.TempDir()
	st := ledger.NewStore(dir)
	spec, _ := engine.DefaultBinaryBeliefSpec("xss_test", `<script>alert("xss")</script> Vendor`, "outage", 0.65, 0.05)
	if err := st.AppendEvent(&epistemev2pb.LedgerEvent{
		EventId:   "e1",
		Timestamp: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
		Payload: &epistemev2pb.LedgerEvent_BeliefRegistered{
			BeliefRegistered: &epistemev2pb.BeliefRegistered{Spec: spec},
		},
	}); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}

	snap, err := st.LoadAt(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("LoadAt: %v", err)
	}

	var buf bytes.Buffer
	if err := RenderLedgerHTML(&buf, snap); err != nil {
		t.Fatalf("RenderLedgerHTML: %v", err)
	}
	html := buf.String()
	for _, needle := range []string{
		`<meta name="color-scheme" content="light dark">`,
		`color-scheme: light dark`,
		`role="region"`,
		`container-type: inline-size`,
		`&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("expected HTML to contain %q", needle)
		}
	}
	if strings.Contains(html, `<script>alert("xss")</script>`) {
		t.Fatal("raw script tag was not escaped!")
	}
}

func TestRenderSimHTMLAndCSV(t *testing.T) {
	res, err := sim.RunScenario(&epistemev2pb.SimScenario{
		Id:              "null",
		Title:           "Null Test",
		Kind:            epistemev2pb.SimScenarioKind_SIM_SCENARIO_KIND_CALIBRATED_NULL,
		Trials:          50,
		Steps:           10,
		Seed:            1,
		InitialPrior:    0.55,
		TrueOutcomeProb: 0.55,
	})
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}

	var htmlBuf bytes.Buffer
	if err := RenderSimHTML(&htmlBuf, []sim.ScenarioResult{res}); err != nil {
		t.Fatalf("RenderSimHTML: %v", err)
	}
	if !strings.Contains(htmlBuf.String(), "<svg") || !strings.Contains(htmlBuf.String(), "<polyline") {
		t.Fatal("expected inline SVG trajectory chart")
	}

	var csvBuf bytes.Buffer
	if err := RenderSimCSV(&csvBuf, []sim.ScenarioResult{res}); err != nil {
		t.Fatalf("RenderSimCSV: %v", err)
	}
	if !strings.Contains(csvBuf.String(), "v2_constitution") {
		t.Fatal("expected CSV to include v2_constitution row")
	}
}
