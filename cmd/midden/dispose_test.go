package main

import (
	"testing"

	"github.com/kayiik/midden/internal/core"
)

// prune and archive change a tool's own store, so they keep to the
// transcripts they were built for: Claude Code's and Copilot CLI's.
func TestOnlyClaudeAndCopilotTranscriptsAreDisposable(t *testing.T) {
	for tool, want := range map[core.Tool]bool{core.ToolClaude: true, core.ToolCopilot: true, core.ToolCodex: false, core.ToolOpencode: false} {
		if got := disposable(core.Session{Tool: tool, TranscriptPath: "transcript.jsonl"}); got != want {
			t.Errorf("%s: disposable = %v, want %v", tool, got, want)
		}
	}
	if disposable(core.Session{Tool: core.ToolClaude}) {
		t.Error("a session without a transcript was disposable")
	}
}
