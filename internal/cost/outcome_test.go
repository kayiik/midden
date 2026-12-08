package cost

import (
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestOutcomeCostPreservesMissingAndZero(t *testing.T) {
	zero := 0.0
	report := Outcome("release-note", []Observation{
		{Session: core.Session{Tool: core.ToolClaude, ID: "one"}, Event: Event{Model: "model-a", USD: &zero, InputTokens: 10}},
		{Session: core.Session{Tool: core.ToolClaude, ID: "one"}, Event: Event{Model: "model-a", InputTokens: 5}},
	})
	if report.Calls != 2 || report.InputTokens != 15 || report.Sessions != 1 {
		t.Fatalf("outcome totals wrong: %+v", report)
	}
	if report.USD == nil || *report.USD != 0 {
		t.Fatalf("recorded zero cost was lost: %+v", report)
	}
	if report.CallsWithoutCost != 1 {
		t.Fatalf("missing cost was counted incorrectly: %+v", report)
	}
}
