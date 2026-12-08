package cost

import (
	"sort"
	"strconv"
	"time"

	"github.com/kayiik/midden/internal/core"
)

type ActivityInterval struct {
	Project         string    `json:"project"`
	Tool            core.Tool `json:"tool"`
	First           time.Time `json:"first_call_at"`
	Last            time.Time `json:"last_call_at"`
	Calls           int       `json:"recorded_calls"`
	Sessions        []string  `json:"source_sessions"`
	OmittedSessions int       `json:"source_sessions_omitted"`
	ObservedSpanMS  int64     `json:"observed_span_ms"`
}

// Activity groups recorded model-call timestamps separated by at most gap.
// An observed span is not continuous activity, attention or hours worked.
// Undated calls are counted separately; session modification time is unused.
func Activity(input []Observation, since time.Time, gap time.Duration) ([]ActivityInterval, int) {
	type key struct {
		tool           core.Tool
		session, event string
	}
	unique := map[key]Observation{}
	for i, item := range input {
		id := item.Event.ID
		if id == "" {
			id = "undesignated-" + strconv.Itoa(i)
		}
		unique[key{item.Session.Tool, item.Session.ID, id}] = item
	}
	items := []Observation{}
	undated := 0
	for _, item := range unique {
		if item.Event.At.IsZero() {
			undated++
			continue
		}
		if !since.IsZero() && item.Event.At.Before(since) {
			continue
		}
		items = append(items, item)
	}
	project := func(item Observation) string {
		if item.Session.Repo != "" {
			return item.Session.Repo
		}
		return item.Session.Dir
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if project(a) != project(b) {
			return project(a) < project(b)
		}
		if a.Session.Tool != b.Session.Tool {
			return a.Session.Tool < b.Session.Tool
		}
		if !a.Event.At.Equal(b.Event.At) {
			return a.Event.At.Before(b.Event.At)
		}
		if a.Session.ID != b.Session.ID {
			return a.Session.ID < b.Session.ID
		}
		return a.Event.ID < b.Event.ID
	})
	rows := []ActivityInterval{}
	sessions := map[string]bool{}
	for _, item := range items {
		at := item.Event.At.UTC()
		p := project(item)
		if len(rows) == 0 || rows[len(rows)-1].Project != p || rows[len(rows)-1].Tool != item.Session.Tool || at.Sub(rows[len(rows)-1].Last) > gap {
			rows = append(rows, ActivityInterval{Project: p, Tool: item.Session.Tool, First: at, Last: at, Sessions: []string{}})
			sessions = map[string]bool{}
		}
		row := &rows[len(rows)-1]
		row.Last = at
		row.Calls++
		row.ObservedSpanMS = at.Sub(row.First).Milliseconds()
		if !sessions[item.Session.ID] {
			sessions[item.Session.ID] = true
			if len(row.Sessions) < 16 {
				row.Sessions = append(row.Sessions, item.Session.ID)
			} else {
				row.OmittedSessions++
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].First.Equal(rows[j].First) {
			return rows[i].First.Before(rows[j].First)
		}
		if rows[i].Project != rows[j].Project {
			return rows[i].Project < rows[j].Project
		}
		return rows[i].Tool < rows[j].Tool
	})
	return rows, undated
}
