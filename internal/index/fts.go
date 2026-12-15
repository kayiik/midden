package index

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/redact"
)

// FTSRecord is one redacted evidence window stored in the derived trigram
// index. It can be rebuilt without changing any source store.
type FTSRecord struct {
	Tool        core.Tool
	SessionID   string
	RecordIndex int64
	RecordID    string
	Body        string
}

// ReplaceSessionRecords rebuilds a session's derived FTS rows atomically.
// Source text is redacted before it reaches the index.
func (d *DB) ReplaceSessionRecords(s core.Session, records []FTSRecord) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(`DELETE FROM records_fts WHERE tool=? AND session_id=?`, string(s.Tool), s.ID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO records_fts(tool,session_id,record_id,body) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, record := range records {
		redacted := redact.Text(record.Body)
		body := strings.TrimSpace(redacted.Text)
		if body == "" {
			continue
		}
		recordID := record.RecordID
		if recordID == "" {
			recordID = strconv.FormatInt(record.RecordIndex, 10)
		}
		if _, err = stmt.Exec(string(s.Tool), s.ID, recordID, body); err != nil {
			return err
		}
		_ = i
	}
	return tx.Commit()
}

// FTSHit is a matching record returned from the derived trigram index.
type FTSHit struct {
	Tool        core.Tool
	SessionID   string
	RecordID    string
	RecordIndex int64
	Body        string
}

// FTSRecordCount reports whether the derived index has any rows.
func (d *DB) FTSRecordCount() (int, error) {
	var count int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM records_fts`).Scan(&count)
	return count, err
}

// SearchFTS searches redacted record text with a trigram FTS5 table. It joins
// the session cache so existing scope filters remain identical to ls/find.
func (d *DB) SearchFTS(query string, sc core.Scope, limit int) ([]FTSHit, error) {
	query = strings.TrimSpace(query)
	if len(query) < 3 {
		return nil, fmt.Errorf("FTS query must contain at least 3 characters")
	}
	if limit < 1 {
		limit = 100
	}
	escaped := strings.ReplaceAll(query, `"`, `""`)
	match := `"` + escaped + `"`

	where := []string{`records_fts MATCH ?`}
	args := []any{match}
	if !sc.IncludeNoise {
		where = append(where, `COALESCE(s.noise,0)=0`)
	}
	if len(sc.Tools) > 0 {
		holes := make([]string, len(sc.Tools))
		for i, tool := range sc.Tools {
			holes[i] = "?"
			args = append(args, string(tool))
		}
		where = append(where, `s.tool IN (`+strings.Join(holes, ",")+`)`)
	}
	if cutoff := sc.Since(); !cutoff.IsZero() {
		where = append(where, `COALESCE(s.updated,0)>=?`)
		args = append(args, cutoff.Unix())
	}
	if sc.Workspace != "" {
		where = append(where, `LOWER(COALESCE(s.dir,'')) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(sc.Workspace))+"%")
	}
	if sc.Repo != "" {
		where = append(where, `LOWER(COALESCE(s.repo,'')) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(sc.Repo))+"%")
	}
	args = append(args, limit)
	sql := `
		SELECT r.tool,r.session_id,r.record_id,r.body
		FROM records_fts r
		JOIN sessions s ON s.tool=r.tool AND s.id=r.session_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY COALESCE(s.updated,0) DESC, r.tool, r.session_id, CAST(r.record_id AS INTEGER), r.record_id
		LIMIT ?`
	rows, err := d.sql.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FTSHit{}
	for rows.Next() {
		var tool, sessionID, recordID, body string
		if err := rows.Scan(&tool, &sessionID, &recordID, &body); err != nil {
			return nil, err
		}
		index := int64(-1)
		if parsed, err := strconv.ParseInt(recordID, 10, 64); err == nil {
			index = parsed
		}
		out = append(out, FTSHit{
			Tool: core.Tool(tool), SessionID: sessionID, RecordID: recordID,
			RecordIndex: index, Body: body,
		})
	}
	return out, rows.Err()
}

// AssayRecords converts evidence candidates into FTS records.
func AssayRecords(tool core.Tool, sessionID string, manifest *assay.Manifest) []FTSRecord {
	if manifest == nil {
		return nil
	}
	out := make([]FTSRecord, 0, len(manifest.Candidates))
	for _, candidate := range manifest.Candidates {
		body := strings.TrimSpace(candidate.Preview)
		if body == "" {
			continue
		}
		out = append(out, FTSRecord{
			Tool: tool, SessionID: sessionID,
			RecordIndex: candidate.Index, RecordID: fmt.Sprintf("%d", candidate.Index),
			Body: body,
		})
	}
	return out
}
