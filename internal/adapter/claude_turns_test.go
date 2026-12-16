package adapter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestClaudeTurnsCountsFullTranscriptAndExcludesToolRecords(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "projects", "long-session")
	if err := os.MkdirAll(projDir, 0700); err != nil {
		t.Fatal(err)
	}

	// Build a 100-record transcript:
	// - 1 summary record (not a turn)
	// - 1 progress record (not a turn)
	// - 3 local-command scaffolding user records (not turns)
	// - 15 tool_result-only user records (not turns)
	// - 5 tool_use-only assistant records (not turns)
	// - 75 conversational user/assistant text turns (> peekLines=60)
	var lines []string
	lines = append(lines, `{"type":"summary","cwd":"/work/long-demo","timestamp":"2026-01-02T10:00:00Z","summary":"Long Claude session with tool calls"}`)
	lines = append(lines, `{"type":"progress","cwd":"/work/long-demo","timestamp":"2026-01-02T10:00:01Z"}`)
	for i := 0; i < 3; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"user","cwd":"/work/long-demo","timestamp":"2026-01-02T10:00:02Z","message":{"role":"user","content":"<local-command-stdout>ok %d</local-command-stdout>"}}`, i))
	}
	for i := 0; i < 15; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"user","cwd":"/work/long-demo","timestamp":"2026-01-02T10:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_%d","content":"command output %d"}]}}`, i, i))
	}
	for i := 0; i < 5; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"assistant","cwd":"/work/long-demo","timestamp":"2026-01-02T10:00:04Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu_%d","name":"bash","input":{"cmd":"ls"}}]}}`, i))
	}
	const wantTurns = 75
	for i := 0; i < wantTurns; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if i%3 == 0 {
			// Block-array text content
			lines = append(lines, fmt.Sprintf(`{"type":"%s","cwd":"/work/long-demo","timestamp":"2026-01-02T10:01:%02dZ","message":{"role":"%s","content":[{"type":"text","text":"Conversational turn %d"}]}}`, role, i%60, role, i+1))
		} else {
			// Plain string content
			lines = append(lines, fmt.Sprintf(`{"type":"%s","cwd":"/work/long-demo","timestamp":"2026-01-02T10:01:%02dZ","message":{"role":"%s","content":"Conversational turn %d"}}`, role, i%60, role, i+1))
		}
	}
	if len(lines) != 100 {
		t.Fatalf("fixture sanity: got %d lines, want 100", len(lines))
	}

	transcriptPath := filepath.Join(projDir, "long-claude-01.jsonl")
	if err := os.WriteFile(transcriptPath, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	c := &Claude{Root: root}
	sessions, err := c.Sessions(core.Scope{IncludeNoise: true})
	if err != nil {
		t.Fatalf("Sessions failed: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	if sessions[0].Turns != wantTurns {
		t.Fatalf("Sessions().Turns = %d, want %d (must not cap at peekLines=%d or count tool_result/tool_use records)", sessions[0].Turns, wantTurns, peekLines)
	}
	if sessions[0].Title != "Long Claude session with tool calls" {
		t.Fatalf("unexpected title: %q", sessions[0].Title)
	}

	harvest, err := c.Harvest(sessions[0], 200)
	if err != nil {
		t.Fatalf("Harvest failed: %v", err)
	}
	if len(harvest.Recent) != wantTurns || harvest.TotalRecords != wantTurns {
		t.Fatalf("Harvest Recent=%d TotalRecords=%d, want %d (must match Sessions().Turns)", len(harvest.Recent), harvest.TotalRecords, wantTurns)
	}
}
