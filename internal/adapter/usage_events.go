package adapter

import (
	"encoding/json"
	"fmt"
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

func (c *Claude) UsageEvents(s core.Session) ([]cost.Event, error) {
	result := []cost.Event{}
	index := 0
	err := eachLine(s.TranscriptPath, func(line []byte) bool {
		index++
		var record struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage *struct {
					Input  int64 `json:"input_tokens"`
					Output int64 `json:"output_tokens"`
					Read   int64 `json:"cache_read_input_tokens"`
					Write  int64 `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &record) != nil || record.Type != "assistant" || record.Message.Usage == nil {
			return true
		}
		m := record.Message
		u := m.Usage
		id := m.ID
		if id == "" {
			id = fmt.Sprintf("record-%d", index)
		}
		result = append(result, cost.Event{ID: id, At: parseISO(record.Timestamp), Model: m.Model, InputTokens: u.Input, OutputTokens: u.Output, CacheRead: u.Read, CacheWrite: u.Write})
		return true
	})
	return result, err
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

func (c *Codex) UsageEvents(s core.Session) ([]cost.Event, error) {
	result, fallback := []cost.Event{}, []cost.Event{}
	model, index := "", 0
	var previous codexTokens
	err := eachLine(s.TranscriptPath, func(line []byte) bool {
		index++
		var rec codexRecord
		if json.Unmarshal(line, &rec) != nil {
			return true
		}
		var p struct {
			Type       string      `json:"type"`
			Model      string      `json:"model"`
			ResponseID string      `json:"response_id"`
			Usage      codexTokens `json:"usage"`
			Info       *struct {
				Total codexTokens `json:"total_token_usage"`
			} `json:"info"`
		}
		if json.Unmarshal(rec.Payload, &p) != nil {
			return true
		}
		if rec.Type == "turn_context" {
			model = p.Model
			return true
		}
		var u codexTokens
		id := fmt.Sprintf("record-%d", index)
		if rec.Type == "token_usage_record" {
			u = p.Usage
			if p.ResponseID != "" {
				id = p.ResponseID
			}
		} else if rec.Type == "event_msg" && p.Type == "token_count" && p.Info != nil {
			total := p.Info.Total
			if total.Total == previous.Total {
				return true
			}
			u = total
			if total.Total > previous.Total {
				u = codexTokens{Input: total.Input - previous.Input, Cached: total.Cached - previous.Cached, CacheWrite: total.CacheWrite - previous.CacheWrite,
					Output: total.Output - previous.Output, Reasoning: total.Reasoning - previous.Reasoning, Total: total.Total - previous.Total}
			}
			previous = total
		} else {
			return true
		}
		e := cost.Event{ID: id, At: parseISO(rec.Timestamp), Model: model, InputTokens: max(u.Input-u.Cached, 0), CacheRead: max(u.Cached, 0),
			CacheWrite: max(u.CacheWrite, 0), OutputTokens: max(u.Output, 0), Reasoning: max(u.Reasoning, 0)}
		if rec.Type == "token_usage_record" {
			result = append(result, e)
		} else {
			fallback = append(fallback, e)
		}
		return true
	})
	if len(result) == 0 {
		result = fallback
	}
	return result, err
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
