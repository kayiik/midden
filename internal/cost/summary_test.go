package cost

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/core"
)

func TestUsageSummaryUsesCallTimeAndKeepsUnknownCostDistinctFromZero(t *testing.T) {
	callTime, _ := time.Parse(time.RFC3339, "2026-10-04T23:30:00-06:00")
	s := core.Session{Tool: core.ToolCodex, ID: "session-a", Dir: "/synthetic/project", Updated: callTime.AddDate(1, 0, 0)}
	zero := 0.0
	rows := Summarize([]Observation{
		{s, Event{ID: "call-1", At: callTime, Model: "model-a", InputTokens: 10}},
		{s, Event{ID: "call-1", At: callTime, Model: "model-a", InputTokens: 100, CacheRead: 200, USD: &zero}},
		{s, Event{ID: "call-2", At: callTime, Model: "model-a", InputTokens: 50}},
		{s, Event{ID: "undated", Model: "model-a", InputTokens: 7}},
	}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	var dated, undated SummaryRow
	for _, row := range rows {
		if row.Week == "undated" {
			undated = row
		} else {
			dated = row
		}
	}
	if dated.Week != "2026-10-05" || dated.InputTokens != 150 || dated.CacheRead != 200 || dated.Calls != 2 || dated.Sessions != 1 ||
		dated.USD == nil || *dated.USD != 0 || dated.CallsWithoutCost != 1 {
		t.Fatalf("dated: %+v", dated)
	}
	if undated.InputTokens != 7 || undated.USD != nil || undated.CallsWithoutCost != 1 {
		t.Fatalf("undated: %+v", undated)
	}
	raw, _ := json.Marshal(dated)
	if !strings.Contains(string(raw), `"usd":0`) {
		t.Fatalf("recorded zero disappeared: %s", raw)
	}
}

func TestUsageSummarySeparatesModelsHarnessesAndActualDateScope(t *testing.T) {
	at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	a := core.Session{Tool: core.ToolClaude, ID: "a", Repo: "synthetic-repo"}
	b := a
	b.Tool = core.ToolCopilot
	rows := Summarize([]Observation{
		{a, Event{ID: "a1", At: at, Model: "one", InputTokens: 100}},
		{a, Event{ID: "a2", At: at, Model: "two", InputTokens: 200}},
		{b, Event{ID: "b1", At: at, Model: "one", InputTokens: 300}},
		{a, Event{ID: "old", At: at.AddDate(0, 0, -10), Model: "one", InputTokens: 900}},
	}, at.Add(-time.Hour))
	if len(rows) != 3 {
		t.Fatalf("groups: %+v", rows)
	}
	var sum int64
	for _, row := range rows {
		sum += row.InputTokens
		if row.Project != "synthetic-repo" {
			t.Fatal("project attribution lost")
		}
	}
	if sum != 600 {
		t.Fatalf("date-filtered input = %d", sum)
	}
}
