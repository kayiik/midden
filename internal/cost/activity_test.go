package cost

import (
	"testing"
	"time"

	"github.com/kayiik/midden/internal/core"
)

func TestActivityUsesActualCallTimesAndLabelsIdleGapsAndUndatedCalls(t *testing.T) {
	start := time.Date(2026, 10, 12, 10, 0, 0, 0, time.UTC)
	s := core.Session{ID: "one", Tool: core.ToolClaude, Repo: "example/work", Updated: start.Add(24 * time.Hour)}
	input := []Observation{
		{s, Event{ID: "a", At: start}}, {s, Event{ID: "b", At: start.Add(2 * time.Minute)}},
		{s, Event{ID: "b", At: start.Add(2 * time.Minute)}}, {s, Event{ID: "c", At: start.Add(9 * time.Minute)}},
		{s, Event{ID: "unknown"}},
	}
	rows, undated := Activity(input, start.Add(-time.Hour), 5*time.Minute)
	if len(rows) != 2 || undated != 1 || rows[0].Calls != 2 || rows[0].ObservedSpanMS != 120000 || rows[1].ObservedSpanMS != 0 || !rows[0].First.Equal(start) {
		t.Fatalf("activity misrepresented: %+v, undated=%d", rows, undated)
	}
	rows, undated = Activity(input, start.Add(5*time.Minute), 5*time.Minute)
	if len(rows) != 1 || rows[0].Calls != 1 || undated != 1 {
		t.Fatalf("scope changed undated attribution: %+v, %d", rows, undated)
	}
}
