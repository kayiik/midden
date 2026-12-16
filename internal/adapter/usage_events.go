package adapter

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
)

func (c *Copilot) UsageEvents(s core.Session) ([]cost.Event, error) {
	db, closeDB, err := openRO(c.storeDB())
	if err != nil {
		return nil, err
	}
	defer closeDB()
	rows, err := db.Query(`SELECT rowid,CAST(created_at AS TEXT),COALESCE(model,''),
		COALESCE(input_tokens,0),COALESCE(output_tokens,0),COALESCE(cache_read_tokens,0),
		COALESCE(cache_write_tokens,0),COALESCE(reasoning_tokens,0),total_nano_aiu,duration_ms
		FROM assistant_usage_events WHERE session_id=? ORDER BY created_at,rowid`, s.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []cost.Event{}
	for rows.Next() {
		var e cost.Event
		var id int64
		var at string
		var credits, duration *int64
		if err := rows.Scan(&id, &at, &e.Model, &e.InputTokens, &e.OutputTokens, &e.CacheRead, &e.CacheWrite, &e.Reasoning, &credits, &duration); err != nil {
			return nil, err
		}
		e.ID, e.At, e.DurationMS = strconv.FormatInt(id, 10), parseUsageTime(at), duration
		if credits != nil {
			amount := float64(*credits) / 1e9
			e.AIU = &amount
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

func (o *Opencode) UsageEvents(s core.Session) ([]cost.Event, error) {
	db, closeDB, err := openRO(o.DB)
	if err != nil {
		return nil, err
	}
	defer closeDB()
	rows, err := db.Query(`SELECT id,data,time_created FROM message WHERE session_id=? ORDER BY time_created,id`, s.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []cost.Event{}
	for rows.Next() {
		var id, raw string
		var timestamp int64
		if err := rows.Scan(&id, &raw, &timestamp); err != nil {
			return nil, err
		}
		var m struct {
			Role   string   `json:"role"`
			Model  string   `json:"modelID"`
			Cost   *float64 `json:"cost"`
			Tokens *struct {
				Input     int64 `json:"input"`
				Output    int64 `json:"output"`
				Reasoning int64 `json:"reasoning"`
				Cache     struct {
					Read  int64 `json:"read"`
					Write int64 `json:"write"`
				} `json:"cache"`
			} `json:"tokens"`
		}
		if json.Unmarshal([]byte(raw), &m) != nil || m.Role != "assistant" || m.Tokens == nil {
			continue
		}
		u := m.Tokens
		result = append(result, cost.Event{ID: id, At: fromUnixMS(timestamp), Model: m.Model, InputTokens: u.Input, OutputTokens: u.Output,
			Reasoning: u.Reasoning, CacheRead: u.Cache.Read, CacheWrite: u.Cache.Write, USD: m.Cost})
	}
	return result, rows.Err()
}

func parseUsageTime(raw string) time.Time {
	if at := parseISO(raw); !at.IsZero() {
		return at
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if n > 100000000000 {
			return fromUnixMS(n)
		}
		if n > 0 {
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}
