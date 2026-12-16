package eval

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/contextpack"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/proxy"
)

func measureLiveProxyEval(t *testing.T, packPath string) (baselinePct, candidatePct float64) {
	t.Helper()
	loaded, err := proxy.LoadPack(packPath)
	if err != nil {
		t.Fatalf("load pack for proxy eval: %v", err)
	}
	if len(loaded.RecordIDs) == 0 {
		t.Fatalf("expected non-empty record IDs in loaded pack")
	}

	var (
		mu          sync.Mutex
		receivedReq []string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		receivedReq = append(receivedReq, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"grounded answer"}}]}`))
	}))
	defer upstream.Close()

	prompts := []string{
		`{"model":"eval-model","messages":[{"role":"user","content":"Why did separate Claude stores collide?"}]}`,
		`{"model":"eval-model","messages":[{"role":"user","content":"Which SessionKey field prevents collisions?"}]}`,
		`{"model":"eval-model","messages":[{"role":"user","content":"Summarize the verified dedupe fix."}]}`,
	}

	sendAll := func(endpoint string) []string {
		mu.Lock()
		receivedReq = nil
		mu.Unlock()
		for _, body := range prompts {
			req, err := http.NewRequest(http.MethodPost, endpoint+"/v1/chat/completions", bytes.NewBufferString(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer eval-upstream-secret-token")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("eval HTTP call to %s failed: %v", endpoint, err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("eval HTTP status = %d, want 200", resp.StatusCode)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		out := make([]string, len(receivedReq))
		copy(out, receivedReq)
		return out
	}

	hasAllPackCitations := func(body string) bool {
		if strings.Contains(body, "ghp_1234567890") {
			t.Fatalf("redacted secret leaked into upstream prompt: %s", body)
		}
		for _, id := range loaded.RecordIDs {
			if !strings.Contains(body, "["+id+"]") {
				return false
			}
		}
		return true
	}

	// 1. Baseline: send directly to upstream without midden-proxy (--pack / --log).
	baselinePayloads := sendAll(upstream.URL)
	baselineGrounded := 0
	for _, body := range baselinePayloads {
		if hasAllPackCitations(body) {
			baselineGrounded++
		}
	}
	baselinePct = float64(baselineGrounded) / float64(len(prompts)) * 100

	// 2. Candidate: send through live midden-proxy with verified pack injection and sanitized JSONL telemetry.
	target, err := proxy.TargetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "proxy-eval-telemetry.jsonl")
	m := &proxy.Metrics{}
	px := httptest.NewServer(proxy.NewHandler(proxy.Options{
		Version: "0.1.0-eval",
		Target:  target,
		Timeout: 5 * time.Second,
		Metrics: m,
		Pack:    loaded,
		Logger:  &proxy.TelemetryLogger{Path: logPath},
	}))
	defer px.Close()

	candidatePayloads := sendAll(px.URL)
	logRaw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read proxy telemetry log: %v", err)
	}
	if strings.Contains(string(logRaw), "eval-upstream-secret-token") || strings.Contains(string(logRaw), "ghp_1234567890") {
		t.Fatalf("proxy telemetry log leaked secret material")
	}
	logLines := strings.Split(strings.TrimSpace(string(logRaw)), "\n")
	if len(logLines) != len(prompts) {
		t.Fatalf("proxy telemetry entries = %d, want %d", len(logLines), len(prompts))
	}

	candidateGroundedAndLogged := 0
	for i, body := range candidatePayloads {
		var entry proxy.TelemetryEntry
		if err := json.Unmarshal([]byte(logLines[i]), &entry); err != nil {
			t.Fatalf("invalid telemetry JSON line %d: %v", i, err)
		}
		if hasAllPackCitations(body) && entry.Status == http.StatusOK && entry.PackInjected && entry.PackTokens == loaded.EstimatedTokens {
			candidateGroundedAndLogged++
		}
	}
	candidatePct = float64(candidateGroundedAndLogged) / float64(len(prompts)) * 100
	return baselinePct, candidatePct
}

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

	proxyBaselinePct, proxyCandidatePct := measureLiveProxyEval(t, packPath)
	pack.Records[0].Text = "Edited after packing."
	edited, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packPath, edited, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := proxy.LoadPack(packPath); err == nil {
		t.Fatal("proxy treated a changed context pack as verified")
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
			proxyBaselinePct,
			proxyCandidatePct,
			false,
			"Measured live via httptest upstream (3 requests baseline direct vs 3 requests through loopback midden-proxy --pack --log): 100% verified pack citation injection and sanitized telemetry with zero secret leakage.",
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
