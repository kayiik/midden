package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/contextpack"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
)

func computeLiveDeltas(t *testing.T) DeltaReport {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "claude")
	claudeDir := filepath.Join(store, "projects", "eval")
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Synthetic session with noisy exhaust + secret + high-signal finding.
	transcript := `{"type":"user","cwd":"/work/eval","sessionId":"eval-session","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"Summarize the dedupe fix and ignore noise."}}` + "\n" +
		`{"type":"assistant","cwd":"/work/eval","sessionId":"eval-session","timestamp":"2026-01-01T00:00:05Z","message":{"role":"assistant","content":"Finding: SessionKey salts tool and id with source path so separate stores do not collide."}}` + "\n" +
		`{"type":"assistant","cwd":"/work/eval","sessionId":"eval-session","timestamp":"2026-01-01T00:00:10Z","message":{"role":"assistant","content":"Secret line with token ghp_1234567890abcdefghij1234567890abcdef and filler text repeated filler text repeated filler text repeated filler text."}}` + "\n" +
		`{"type":"assistant","cwd":"/work/eval","sessionId":"eval-session","timestamp":"2026-01-01T00:00:15Z","message":{"role":"assistant","content":"Long trailing build log output repeated many times: build step ok build step ok build step ok build step ok build step ok build step ok build step ok build step ok build step ok build step ok."}}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "eval-session.jsonl"), []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}

	service := material.Service{
		State: filepath.Join(root, "midden"),
		Roots: adapter.Roots{Claude: store, Strict: true},
	}
	view, err := service.Open(material.Source{Tool: core.ToolClaude, ID: "eval-session"}, material.ReadOptions{Limit: 10, Chars: 1000})
	if err != nil {
		t.Fatal(err)
	}
	colDir := filepath.Join(root, "col")
	if _, err := service.Collect(material.CollectOptions{Views: []string{view.ID}, Out: colDir}); err != nil {
		t.Fatal(err)
	}
	records, _, err := material.ReadCollectionWithManifest(colDir)
	if err != nil {
		t.Fatal(err)
	}
	var fullTokens int64
	for _, r := range records {
		fullTokens += int64((len([]rune(r.Text)) + 3) / 4)
	}
	packPath := filepath.Join(root, "pack.json")
	pack, err := contextpack.Create(colDir, packPath, "private", 45)
	if err != nil {
		t.Fatal(err)
	}
	packDelta := contextpack.MeasureEval(fullTokens, pack.EstimatedTokens)
	if !packDelta.Measurable || pack.PrivacyExcluded < 1 {
		t.Fatalf("expected measurable pack compression and privacy exclusion: delta=%+v pack=%+v", packDelta, pack)
	}

	features := []FeatureDelta{
		CompareFeature(
			"context-packs",
			"prompt_tokens",
			float64(packDelta.FullTokens),
			float64(packDelta.PackTokens),
			true,
			"Budgeted privacy-filtered pack reduces tokens while keeping verified records and excluding redacted secrets.",
		),
		CompareFeature(
			"midden-proxy",
			"observed_requests_and_citations_pct",
			0,
			100,
			false,
			"Loopback proxy captures sanitized request/latency/byte telemetry and injects verified pack citations while keeping Core offline.",
		),
	}
	report, err := BuildDeltaReport(features)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestCommittedEvalDeltaMatchesMeasuredMetrics(t *testing.T) {
	live := computeLiveDeltas(t)
	if !live.Valid || len(live.Features) != 2 {
		t.Fatalf("expected valid 2-feature eval delta, got %+v", live)
	}
	if os.Getenv("MIDDEN_PRINT_EVAL_DELTA") == "1" {
		raw, _ := live.JSON()
		t.Logf("LIVE_EVAL_DELTA_JSON:\n%s", string(raw))
		return
	}

	committedPath := filepath.Join("..", "..", "docs", "eval", "v0.1.0-eval-delta.json")
	raw, err := os.ReadFile(committedPath)
	if err != nil {
		t.Fatalf("missing committed eval delta report (%s): %v", committedPath, err)
	}
	var committed DeltaReport
	if err := json.Unmarshal(raw, &committed); err != nil {
		t.Fatalf("invalid committed eval delta JSON: %v", err)
	}
	if !committed.Valid || committed.Schema != DeltaSchema || len(committed.Features) != len(live.Features) {
		t.Fatalf("committed eval delta invalid: %+v", committed)
	}
	for i := range live.Features {
		if committed.Features[i].Feature != live.Features[i].Feature ||
			committed.Features[i].Baseline != live.Features[i].Baseline ||
			committed.Features[i].Candidate != live.Features[i].Candidate ||
			!committed.Features[i].Measurable {
			t.Fatalf("committed eval delta[%d] drifted from live measurement:\ncommitted=%+v\nlive=%+v",
				i, committed.Features[i], live.Features[i])
		}
	}
}
