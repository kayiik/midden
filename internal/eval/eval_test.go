package eval

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/plugin"
)

func fixtureJSON(name, want, reject string) []byte {
	candidate := plugin.NewExtractorCandidate("finding", "assistant", "A deterministic synthetic finding.", []plugin.SourceRef{{
		Tool: core.ToolClaude, SessionID: "synthetic", RecordID: "0",
	}})
	if reject == "seeded-regression" {
		candidate.Text = "A seeded-regression result."
	}
	fixture := Fixture{
		Schema: FixtureSchema, Name: name, Seed: "synthetic",
		Candidates: []plugin.ExtractorCandidate{candidate},
		Want:       []string{want}, Reject: []string{reject},
	}
	raw, _ := json.Marshal(fixture)
	return raw
}

func TestAddAndRunAndSeededRegression(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "evals")
	path, err := Add(dir, "pass", fixtureJSON("pass", "synthetic finding", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, "pass.json") {
		t.Fatalf("unexpected eval path: %s", path)
	}
	report, err := Run(dir)
	if err != nil || !report.Valid || report.Tests != 1 || report.Passed != 1 {
		t.Fatalf("eval did not pass: %+v, %v", report, err)
	}

	if _, err = Add(dir, "regression", fixtureJSON("regression", "synthetic finding", "seeded-regression")); err != nil {
		t.Fatal(err)
	}
	report, err = Run(dir)
	if err == nil || report.Valid || report.Failed == 0 {
		t.Fatalf("seeded regression did not fail the suite: %+v, %v", report, err)
	}
}

func TestRunFailsOnZeroTests(t *testing.T) {
	report, err := Run(t.TempDir())
	if err == nil || report.Valid || report.Tests != 0 || report.Failed == 0 {
		t.Fatalf("zero-test suite did not fail: %+v, %v", report, err)
	}
}
