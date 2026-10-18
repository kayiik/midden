package cost

import (
	"sort"
	"strconv"
	"time"

	"github.com/kayiik/midden/internal/core"
)

// Event is one recorded model call. Optional amounts distinguish an absent
// cost/duration from a recorded zero. Timestamp is the call's, not its
// session's modification time.
type Event struct {
	ID           string    `json:"id"`
	At           time.Time `json:"at"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CacheRead    int64     `json:"cache_read_tokens"`
	CacheWrite   int64     `json:"cache_write_tokens"`
	Reasoning    int64     `json:"reasoning_tokens"`
	USD          *float64  `json:"usd,omitempty"`
	AIU          *float64  `json:"aiu,omitempty"`
	DurationMS   *int64    `json:"duration_ms,omitempty"`
}

type EventReader interface {
	UsageEvents(session core.Session) ([]Event, error)
}

type Observation struct {
	Session core.Session
	Event   Event
}

type SummaryRow struct {
	Project          string    `json:"project"`
	Week             string    `json:"week"`
	Tool             core.Tool `json:"tool"`
	Model            string    `json:"model"`
	Calls            int       `json:"calls"`
	Sessions         int       `json:"sessions"`
	InputTokens      int64     `json:"input_tokens"`
	OutputTokens     int64     `json:"output_tokens"`
	CacheRead        int64     `json:"cache_read_tokens"`
	CacheWrite       int64     `json:"cache_write_tokens"`
	Reasoning        int64     `json:"reasoning_tokens"`
	USD              *float64  `json:"usd,omitempty"`
	AIU              *float64  `json:"aiu,omitempty"`
	DurationMS       *int64    `json:"duration_ms,omitempty"`
	CallsWithoutCost int       `json:"calls_without_cost"`
}

// Summarize groups actual recorded calls by project, UTC Monday week,
// model and harness. An undated call has its own bucket; it is never silently
// attributed to the current week. A repeated event ID is replaced by its
// latest observation, rather than double-counted.
func Summarize(input []Observation, since time.Time) []SummaryRow {
	type identity struct {
		tool           core.Tool
		session, event string
	}
	unique := map[identity]Observation{}
	for i, item := range input {
		id := item.Event.ID
		if id == "" {
			id = "undesignated-" + strconv.Itoa(i)
		}
		unique[identity{item.Session.Tool, item.Session.ID, id}] = item
	}
	identities := make([]identity, 0, len(unique))
	for id := range unique {
		identities = append(identities, id)
	}
	sort.Slice(identities, func(i, j int) bool {
		a, b := identities[i], identities[j]
		if a.tool != b.tool {
			return a.tool < b.tool
		}
		if a.session != b.session {
			return a.session < b.session
		}
		return a.event < b.event
	})
	type key struct {
		project, week, model string
		tool                 core.Tool
	}
	type bucket struct {
		row      SummaryRow
		sessions map[string]bool
	}
	groups := map[key]*bucket{}
	for _, id := range identities {
		item := unique[id]
		s, e := item.Session, item.Event
		if !since.IsZero() && !e.At.IsZero() && e.At.Before(since) {
			continue
		}
		project := s.Repo
		if project == "" {
			project = s.Dir
		}
		week := "undated"
		if !e.At.IsZero() {
			t := e.At.UTC()
			day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			week = day.AddDate(0, 0, -(int(day.Weekday())+6)%7).Format("2006-01-02")
		}
		model := e.Model
		if model == "" {
			model = "not recorded"
		}
		k := key{project, week, model, s.Tool}
		b := groups[k]
		if b == nil {
			b = &bucket{row: SummaryRow{Project: project, Week: week, Model: model, Tool: s.Tool}, sessions: map[string]bool{}}
			groups[k] = b
		}
		r := &b.row
		r.Calls++
		b.sessions[s.ID] = true
		r.Sessions = len(b.sessions)
		r.InputTokens += e.InputTokens
		r.OutputTokens += e.OutputTokens
		r.CacheRead += e.CacheRead
		r.CacheWrite += e.CacheWrite
		r.Reasoning += e.Reasoning
		if e.USD != nil {
			if r.USD == nil {
				r.USD = new(float64)
			}
			*r.USD += *e.USD
		}
		if e.AIU != nil {
			if r.AIU == nil {
				r.AIU = new(float64)
			}
			*r.AIU += *e.AIU
		}
		if e.USD == nil && e.AIU == nil {
			r.CallsWithoutCost++
		}
		if e.DurationMS != nil {
			if r.DurationMS == nil {
				r.DurationMS = new(int64)
			}
			*r.DurationMS += *e.DurationMS
		}
	}
	rows := []SummaryRow{}
	for _, b := range groups {
		rows = append(rows, b.row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Week != b.Week {
			return a.Week > b.Week
		}
		if a.Tool != b.Tool {
			return a.Tool < b.Tool
		}
		return a.Model < b.Model
	})
	return rows
}
