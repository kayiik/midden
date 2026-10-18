package adapter

import (
	"context"
	"encoding/json"
	"time"

	"github.com/kayiik/midden/internal/core"
)

// SearchRecords streams visible text parts in the same order as evidence
// reads. The ordinal includes non-text rows, so a hit points at the actual
// source record, not an index in a filtered list. Tool and bookkeeping parts
// are not conversation text.
func (o *Opencode) SearchRecords(s core.Session, visit func(index int64, text string, bytes int64) bool) error {
	db, closeDB, err := openRO(o.DB)
	if err != nil {
		return err
	}
	defer closeDB()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT data FROM part WHERE session_id = ? ORDER BY time_created,id`, s.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var index int64
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var part struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		text := ""
		if json.Unmarshal([]byte(raw), &part) == nil && part.Type == "text" {
			text = part.Text
		}
		if !visit(index, text, int64(len(raw))) {
			return nil
		}
		index++
	}
	return rows.Err()
}
