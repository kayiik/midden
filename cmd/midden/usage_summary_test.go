package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestUsageSummaryDeduplicatesRepeatedCompatibilityWarnings(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"untested-a", "untested-b"} {
		path := filepath.Join(root, "projects", "fixture", id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		text := `{"type":"user","cwd":"/synthetic/work","version":"2.1.273","timestamp":"2026-10-07T00:00:00Z","message":{"content":"Synthetic warning fixture."}}` + "\n"
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB"} {
		t.Setenv(key, "")
	}
	t.Setenv("MIDDEN_CLAUDE_ROOT", root)

	var text bytes.Buffer
	if err := runUsage([]string{"summary", "--sources-only", "--days", "0", "--limit", "100"}, &text); err != nil {
		t.Fatal(err)
	}
	want := "claude: 2 session(s) written by untested version(s) 2.1.273 (tested 2.1.233 to 2.1.272)"
	if got := text.String(); !strings.Contains(got, want) || strings.Count(got, "written by untested") != 1 {
		t.Fatalf("text compatibility warnings:\n%s", got)
	}

	var jsonOut bytes.Buffer
	if err := runUsage([]string{"summary", "--sources-only", "--days", "0", "--limit", "100", "--json"}, &jsonOut); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Partial  bool     `json:"partial"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(jsonOut.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Partial || len(report.Warnings) != 1 || report.Warnings[0] != want {
		t.Fatalf("json compatibility warnings: %+v", report)
	}
}

func TestUsageSummaryDeduplicatesUnknownWriterVersions(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"unknown-a", "unknown-b"} {
		path := filepath.Join(root, "projects", "fixture", id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		text := `{"type":"user","cwd":"/synthetic/work","timestamp":"2026-10-07T00:00:00Z","message":{"content":"Synthetic unknown writer."}}` + "\n"
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB"} {
		t.Setenv(key, "")
	}
	t.Setenv("MIDDEN_CLAUDE_ROOT", root)

	var text bytes.Buffer
	if err := runUsage([]string{"summary", "--sources-only", "--days", "0", "--limit", "100"}, &text); err != nil {
		t.Fatal(err)
	}
	want := "claude: 2 session(s) with unknown or missing writer version (tested 2.1.233 to 2.1.272)"
	if got := text.String(); !strings.Contains(got, want) || strings.Count(got, "unknown or missing writer version") != 1 {
		t.Fatalf("text unknown warnings:\n%s", got)
	}

	var jsonOut bytes.Buffer
	if err := runUsage([]string{"summary", "--sources-only", "--days", "0", "--limit", "100", "--json"}, &jsonOut); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Partial  bool     `json:"partial"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(jsonOut.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Partial || len(report.Warnings) != 1 || report.Warnings[0] != want {
		t.Fatalf("json unknown warnings: %+v", report)
	}
}
