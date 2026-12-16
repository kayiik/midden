package adapter

import (
	"database/sql"
	"encoding/json"
	"os"
	"strings"

	"github.com/kayiik/midden/internal/harness"
)

// peekLines is the default metadata scan window at the start of a transcript.
const peekLines = 60

// transcriptVersion reads only identifying metadata, not a format/schema
// version (Copilot's data.version is a number, unrelated to copilotVersion).
func transcriptVersion(path string) string {
	return transcriptVersionWithPaths(path, []string{"version", "data.copilotVersion"})
}

func transcriptVersionWithPaths(path string, paths []string) string {
	if fi, err := os.Stat(path); err == nil {
		if entry, hit := cachedPeek(path, fi.Size(), fi.ModTime()); hit && entry.Version != "" {
			return entry.Version
		}
	}
	if len(paths) == 0 {
		paths = []string{"version", "data.copilotVersion"}
	}
	version, lines := "", 0
	eachLine(path, func(line []byte) bool {
		lines++
		var obj map[string]any
		if json.Unmarshal(line, &obj) == nil {
			version = strings.TrimSpace(firstPathString(obj, paths))
		}
		return version == "" && lines < peekLines
	})
	return version
}

// Keep unused-import guard clean when harness helpers are referenced.
var _ = harness.PathString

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
