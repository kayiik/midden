package adapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
)

// TestHarnessOverrideAdaptsToSchemaDriftWithoutCodeChanges proves that when an
// existing harness changes its directory layout, JSON field paths, token usage
// keys, or version range, dropping a declarative JSON profile adapts Midden
// without modifying or recompiling any Go code.
func TestHarnessOverrideAdaptsToSchemaDriftWithoutCodeChanges(t *testing.T) {
	t.Cleanup(func() { _ = ResetHarnesses() })

	// 1. Write an override profile simulating a hypothetical Claude v3 layout:
	//    - transcripts live under "transcripts/" instead of "projects/"
	//    - text lives at "body.text" instead of "message.content"
	//    - usage lives at "metrics.{in_tok,out_tok}" instead of "message.usage"
	//    - version lives at "cli.ver" and tested range is 3.0.0..3.2.0
	profileDir := t.TempDir()
	override := `{
		"schema": "midden.harness-profile/v1",
		"tool": "claude",
		"display_name": "Claude Code v3 Override",
		"driver": "jsonl-tree",
		"tested_versions": ["3.0.0", "3.2.0"],
		"discovery": {
			"default_root": "~/.claude",
			"env_var": "MIDDEN_CLAUDE_ROOT",
			"sessions_subdir": "transcripts",
			"file_ext": ".jsonl"
		},
		"resume": {
			"command": "claude-v3 resume {{id}}",
			"command_with_instruction": "claude-v3 resume {{id}} --msg {{instruction}}"
		},
		"records": {
			"peek_lines": 60,
			"type_path": "kind",
			"timestamp_path": "ts",
			"cwd_path": "workspace",
			"version_paths": ["cli.ver"],
			"role_path": "body.speaker",
			"text_paths": ["body.text"],
			"turn_types": ["human", "model"],
			"turn_roles": ["user", "assistant"],
			"count_full_turns": true
		},
		"usage": {
			"mode": "per-record",
			"record_type": "model",
			"event_id_path": "evt_id",
			"model_path": "model_name",
			"usage_path": "metrics",
			"input_tokens": "in_tok",
			"output_tokens": "out_tok"
		},
		"assay_kinds": {
			"human": "signal",
			"model": "signal",
			"tool_blob": "exhaust"
		}
	}`
	if err := os.WriteFile(filepath.Join(profileDir, "claude.json"), []byte(override), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadHarnessDir(profileDir); err != nil {
		t.Fatalf("LoadHarnessDir failed: %v", err)
	}

	// 2. Write a synthetic transcript matching the drifted v3 schema.
	store := t.TempDir()
	txDir := filepath.Join(store, "transcripts", "demo")
	if err := os.MkdirAll(txDir, 0700); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join([]string{
		`{"kind":"human","ts":"2026-06-01T10:00:00Z","workspace":"/work/v3","cli":{"ver":"3.1.0"},"body":{"speaker":"user","text":"Explain the drifted schema override."}}`,
		`{"kind":"tool_blob","ts":"2026-06-01T10:00:02Z","workspace":"/work/v3","data":"big noisy tool dump"}`,
		`{"kind":"model","ts":"2026-06-01T10:00:05Z","workspace":"/work/v3","evt_id":"m-1","model_name":"claude-v3","body":{"speaker":"assistant","text":"Config overrides adapt immediately without recompiling."},"metrics":{"in_tok":420,"out_tok":85}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(txDir, "v3-session.jsonl"), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}

	c := &Claude{Root: store}
	sessions, err := c.Sessions(core.Scope{IncludeNoise: true})
	if err != nil {
		t.Fatalf("Sessions with v3 override failed: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	s := sessions[0]
	if s.Turns != 2 || s.Version != "3.1.0" || s.Title != "Explain the drifted schema override." {
		t.Fatalf("unexpected v3 session metadata: %+v", s)
	}
	if status, warn := s.Compatibility(); status != "tested" {
		t.Fatalf("Compatibility = (%q, %q), want tested", status, warn)
	}
	if got := c.ResumeCmd(s, "continue"); !strings.HasPrefix(got, "claude-v3 resume v3-session --msg ") {
		t.Fatalf("unexpected custom ResumeCmd: %q", got)
	}

	h, err := c.Harvest(s, 10)
	if err != nil || len(h.Recent) != 2 {
		t.Fatalf("Harvest failed: err=%v recent=%d", err, len(h.Recent))
	}
	m, err := c.Assay(s, 10)
	if err != nil || m.Counts[assay.Signal.String()] != 2 || m.Counts[assay.Exhaust.String()] != 1 {
		t.Fatalf("Assay failed: err=%v counts=%+v", err, m.Counts)
	}
	u, err := c.Usage(s.ID)
	if err != nil || u.InputTokens != 420 || u.OutputTokens != 85 || u.Model != "claude-v3" {
		t.Fatalf("Usage failed: err=%v usage=%+v", err, u)
	}
	events, err := c.UsageEvents(s)
	if err != nil || len(events) != 1 || events[0].ID != "m-1" || events[0].InputTokens != 420 {
		t.Fatalf("UsageEvents failed: err=%v events=%+v", err, events)
	}
}

// TestCustomFifthHarnessWorksPurelyFromJSONConfig proves that a brand-new AI
// CLI harness ("gemini") can be discovered, harvested, assayed, and measured
// end-to-end purely from a JSON profile with zero Go adapter code.
func TestCustomFifthHarnessWorksPurelyFromJSONConfig(t *testing.T) {
	t.Cleanup(func() { _ = ResetHarnesses() })

	profileDir := t.TempDir()
	geminiProfile := `{
		"schema": "midden.harness-profile/v1",
		"tool": "gemini",
		"display_name": "Gemini CLI",
		"driver": "jsonl-tree",
		"tested_versions": ["1.0.0", "1.5.0"],
		"discovery": {
			"default_root": "~/.gemini",
			"env_var": "MIDDEN_GEMINI_ROOT",
			"sessions_subdir": "chats",
			"file_ext": ".jsonl",
			"id_prefix": "gem_"
		},
		"resume": {
			"command": "gemini --resume {{id}}",
			"command_with_instruction": "gemini --resume {{id}} {{instruction}}"
		},
		"records": {
			"peek_lines": 50,
			"type_path": "event",
			"timestamp_path": "at",
			"cwd_path": "dir",
			"version_paths": ["gemini_version"],
			"role_path": "role",
			"text_paths": ["parts"],
			"text_block_types": ["text"],
			"turn_types": ["turn"],
			"turn_roles": ["user", "assistant"],
			"count_full_turns": true
		},
		"usage": {
			"mode": "per-record",
			"record_type": "turn",
			"event_id_path": "call_id",
			"model_path": "model",
			"usage_path": "usage",
			"input_tokens": "prompt_tokens",
			"output_tokens": "candidates_tokens",
			"cache_read_tokens": "cached_tokens"
		},
		"assay_kinds": {
			"turn": "signal",
			"tool_trace": "exhaust"
		}
	}`
	if err := os.WriteFile(filepath.Join(profileDir, "gemini.json"), []byte(geminiProfile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadHarnessDir(profileDir); err != nil {
		t.Fatalf("LoadHarnessDir failed: %v", err)
	}

	store := t.TempDir()
	chatDir := filepath.Join(store, "chats", "proj")
	if err := os.MkdirAll(chatDir, 0700); err != nil {
		t.Fatal(err)
	}
	transcript := strings.Join([]string{
		`{"event":"turn","at":"2026-07-01T09:00:00Z","dir":"/work/gemini-app","gemini_version":"1.2.0","role":"user","parts":[{"type":"text","text":"Design a zero-code harness loader."}]}`,
		`{"event":"tool_trace","at":"2026-07-01T09:00:01Z","dir":"/work/gemini-app","output":"trace bytes"}`,
		`{"event":"turn","at":"2026-07-01T09:00:05Z","dir":"/work/gemini-app","call_id":"g-99","model":"gemini-2.5-pro","role":"assistant","parts":[{"type":"text","text":"Load midden.harness-profile/v1 JSON files into the generic JSONL driver."}],"usage":{"prompt_tokens":300,"candidates_tokens":90,"cached_tokens":120}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(chatDir, "gem_001.jsonl"), []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}

	// Verify ID-prefix narrowing recognized "gem_" from the JSON profile.
	if tool, ok := toolFromID("gem_001"); !ok || tool != core.Tool("gemini") {
		t.Fatalf("toolFromID(gem_001) = (%q, %v), want (gemini, true)", tool, ok)
	}

	roots := Roots{Extra: map[string]string{"gemini": store}, Strict: true}
	sessions, errs := CollectWithRoots(core.Scope{IncludeNoise: true}, roots)
	if len(errs) != 0 || len(sessions) != 1 {
		t.Fatalf("CollectWithRoots for custom gemini harness failed: sessions=%+v errs=%v", sessions, errs)
	}
	s := sessions[0]
	if s.Tool != core.Tool("gemini") || s.ID != "gem_001" || s.Turns != 2 || s.Version != "1.2.0" {
		t.Fatalf("unexpected gemini session: %+v", s)
	}
	if status, warn := s.Compatibility(); status != "tested" {
		t.Fatalf("gemini Compatibility = (%q, %q), want tested", status, warn)
	}

	a := FindWithRoots(core.Tool("gemini"), roots)
	if a == nil {
		t.Fatal("FindWithRoots returned nil for custom gemini harness")
	}
	h, err := a.(core.Harvester).Harvest(s, 10)
	if err != nil || len(h.Recent) != 2 {
		t.Fatalf("gemini Harvest failed: err=%v recent=%d", err, len(h.Recent))
	}
	m, err := a.(Assayer).Assay(s, 10)
	if err != nil || m.Counts[assay.Signal.String()] != 2 || m.Counts[assay.Exhaust.String()] != 1 {
		t.Fatalf("gemini Assay failed: err=%v counts=%+v", err, m.Counts)
	}
	if len(m.Candidates) != 2 || !strings.Contains(m.Candidates[0].Preview, "zero-code harness loader") {
		t.Fatalf("gemini Assay candidates missing extracted profile text: %+v", m.Candidates)
	}
	u, err := a.(cost.Reader).Usage("gem_001")
	if err != nil || u.InputTokens != 300 || u.OutputTokens != 90 || u.CacheRead != 120 || u.Model != "gemini-2.5-pro" {
		t.Fatalf("gemini Usage failed: err=%v usage=%+v", err, u)
	}
	if got := a.ResumeCmd(s, ""); got != "gemini --resume gem_001" {
		t.Fatalf("gemini ResumeCmd = %q", got)
	}
	if err := CheckDestination(filepath.Join(store, "out"), roots); err == nil {
		t.Fatal("CheckDestination allowed writing inside custom gemini source store")
	}
	if err := CheckDestination(filepath.Join(t.TempDir(), "out"), roots); err != nil {
		t.Fatalf("CheckDestination rejected safe destination outside custom gemini store: %v", err)
	}
}
