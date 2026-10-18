package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUsageSummaryReadsTimestampedCallsFromAnExplicitStore(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects", "fixture", "summary-session.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	text := `{"type":"user","cwd":"/synthetic/work","version":"2.1.272","timestamp":"2026-10-07T00:00:00Z","message":{"content":"Make a report."}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-07T12:00:00Z","message":{"id":"call-1","model":"model-a","usage":{"input_tokens":100,"output_tokens":10}}}` + "\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB"} {
		t.Setenv(key, "")
	}
	var out bytes.Buffer
	if err := runUsage([]string{"summary", "--claude-root", root, "--sources-only", "--days", "0", "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Rows []struct {
			Week  string `json:"week"`
			Input int64  `json:"input_tokens"`
		} `json:"rows"`
		Missing int `json:"sessions_without_usage"`
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Week != "2026-10-05" || report.Rows[0].Input != 100 || report.Missing != 0 {
		t.Fatalf("%s", out.String())
	}
}
