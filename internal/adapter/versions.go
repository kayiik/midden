package adapter

import (
	"database/sql"
	"encoding/json"
	"os"
)

// transcriptVersion reads only identifying metadata, not a format/schema
// version (Copilot's data.version is a number, unrelated to copilotVersion).
func transcriptVersion(path string) string {
	if fi, err := os.Stat(path); err == nil {
		if entry, hit := cachedPeek(path, fi.Size(), fi.ModTime()); hit && entry.Version != "" {
			return entry.Version
		}
	}
	version, lines := "", 0
	eachLine(path, func(line []byte) bool {
		lines++
		var record struct {
			Version string `json:"version"`
			Data    struct {
				CopilotVersion string `json:"copilotVersion"`
			} `json:"data"`
		}
		if json.Unmarshal(line, &record) == nil {
			version = record.Version
			if version == "" {
				version = record.Data.CopilotVersion
			}
		}
		return version == "" && lines < peekLines
	})
	return version
}

func optionalSessionVersion(db *sql.DB) string {
	rows, err := db.Query(`PRAGMA table_info(session)`)
	if err != nil {
		return `''`
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var value any
		if rows.Scan(&cid, &name, &kind, &notNull, &value, &pk) == nil && name == "version" {
			return `COALESCE(s.version,'')`
		}
	}
	return `''`
}
