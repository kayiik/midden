package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindAfterAssaySeesNewSessionsAndAppendedRecords(t *testing.T) {
	fixture := newContractFixture(t, false)
	t.Setenv("MIDDEN_SOURCES_ONLY", "1")
	project := filepath.Join(fixture.home, "claude", "projects", "synthetic")
	var rows []map[string]any
	for i := range 11 {
		line := "ordinary discussion"
		switch i {
		case 2:
			line = "horizon first decision"
		case 10:
			line = "horizon corrected decision"
		}
		rows = append(rows, message("user", i, map[string]any{"content": line}))
	}
	writeTranscript(t, project, "history-a", rows...)
	if scan := runCLIJSON(t, "scan", "--assay"); number(t, scan, "assayed") != 1 || number(t, scan, "failed") != 0 {
		t.Fatalf("assay: %v", scan)
	}
	rows = append(rows, message("user", 11, map[string]any{"content": "horizon follow-up"}))
	writeTranscript(t, project, "history-a", rows...)
	writeTranscript(t, project, "history-b", message("user", 12, map[string]any{"content": "horizon next development"}))

	got := runCLIJSON(t, "find", "horizon", "--all")
	if number(t, got, "scanned") != 2 || number(t, got, "matched") != 2 || number(t, got, "skipped") != 0 || lookup(t, got, "truncated") != false ||
		number(t, got, "hits.0.matches") != 3 || text(t, got, "hits.1.session.id") != "history-b" {
		t.Errorf("incomplete live results: %v", got)
	}
	if text(t, got, "hits.0.record_selector") != "claude:history-a:2" || text(t, got, "hits.0.excerpt") != "horizon first decision" {
		t.Errorf("excerpt and selector must both reference the first match: %v", got)
	}
	bounded := runCLIJSON(t, "find", "horizon", "--all", "--scan", "1")
	if number(t, bounded, "scanned") != 1 || number(t, bounded, "skipped") != 1 {
		t.Errorf("scan bound not reported: %v", bounded)
	}
	writeTranscript(t, project, "unidentifiable", map[string]any{"type": "user", "cwd": ""})
	partial := runCLIJSON(t, "find", "horizon", "--all")
	if number(t, partial, "matched") != 2 || lookup(t, partial, "truncated") != true {
		t.Errorf("partial source inventory reported as complete: %v", partial)
	}
}

func TestFindRankedPagesRetainSelectorsAndDeterministicOmissions(t *testing.T) {
	fixture := newContractFixture(t, false)
	project := filepath.Join(fixture.home, "claude", "projects", "synthetic")
	for i, count := range []int{3, 2, 1} {
		rows := []map[string]any{}
		for n := 0; n < count; n++ {
			rows = append(rows, message("user", n+1, map[string]any{"content": "A synthetic ranked needle."}))
		}
		writeTranscript(t, project, fmt.Sprintf("rank-%d", i), rows...)
	}
	runCLIJSON(t, "scan", "--assay")
	result := runCLI(t, "find", "ranked needle", "--limit", "1", "--offset", "1", "--json", "--all")
	if result.code != 0 {
		t.Fatalf("find: %d %s", result.code, result.stderr)
	}
	var report struct {
		Hits []struct {
			Session  struct{ ID string }
			Selector string `json:"record_selector"`
		}
		Offset, Matched, Omitted int
		Next                     int `json:"next_offset"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Hits) != 1 || report.Hits[0].Session.ID != "rank-1" || report.Hits[0].Selector != "claude:rank-1:0" || report.Offset != 1 || report.Matched != 3 || report.Omitted != 1 || report.Next != 2 {
		t.Fatalf("ranked page: %s", result.stdout)
	}
	if invalid := runCLI(t, "find", "ranked needle", "--offset", "99", "--json", "--all"); invalid.code == 0 || invalid.stdout != "" {
		t.Fatalf("invalid offset succeeded: %+v", invalid)
	}
}

func TestUsageActivityAndLargeSummaryPagesKeepTheirStructuredBounds(t *testing.T) {
	fixture := newContractFixture(t, false)
	project := filepath.Join(fixture.home, "claude", "projects", "synthetic")
	rows := []map[string]any{}
	for i := 0; i < 100; i++ {
		rows = append(rows, message("assistant", i%9+1, map[string]any{"id": fmt.Sprintf("call-%d", i), "model": fmt.Sprintf("model-%03d-", i) + strings.Repeat("x", 200), "usage": map[string]int{"input_tokens": 10, "output_tokens": 1}, "content": "A synthetic model call."}))
	}
	writeTranscript(t, project, "activity-session", rows...)
	result := runCLI(t, "usage", "summary", "--all", "--days", "0", "--limit", "100", "--json")
	if result.code != 0 || len(result.stdout) > 16<<10 {
		t.Fatalf("summary bound: %d, %d, %s", result.code, len(result.stdout), result.stderr)
	}
	var page struct {
		Rows  []any
		Next  *int `json:"next_offset"`
		Total int
	}
	if err := json.Unmarshal([]byte(result.stdout), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) == 0 || len(page.Rows) >= 100 || page.Next == nil || page.Total != 100 {
		t.Fatalf("summary did not page honestly: %s", result.stdout)
	}
	activity := runCLI(t, "usage", "activity", "--all", "--days", "0", "--json")
	if activity.code != 0 || !strings.Contains(activity.stdout, "first_call_at") || !strings.Contains(activity.stdout, "not continuous activity") {
		t.Fatalf("activity: %+v", activity)
	}
}
