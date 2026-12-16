package assay

import (
	"strings"
	"testing"
	"time"
)

func TestReplayToolInvocationsAreExplicitEvidenceNotDefaultProse(t *testing.T) {
	for _, fixture := range []struct{ tool, kind, body string }{
		{"claude", "assistant", `{"message":{"content":[{"type":"tool_use","name":"bash","input":{"command":"echo RECORDED_ONLY"}}]}}`},
		{"copilot", "tool.execution_start", `{"data":{"toolName":"bash","arguments":{"command":"echo RECORDED_ONLY"}}}`},
		{"opencode", "tool", `{"tool":"bash","state":{"input":{"command":"echo RECORDED_ONLY"},"output":"recorded result"}}`},
	} {
		t.Run(fixture.tool, func(t *testing.T) {
			for _, include := range []bool{false, true} {
				scanner := NewEvidenceScanner("synthetic", fixture.tool, Selection{MaxRecords: 10, MaxChars: 1024, IncludeTools: include})
				scanner.Observe(fixture.kind, "", []byte(fixture.body), time.Time{})
				manifest := scanner.Manifest()
				if !include && len(manifest.Candidates) != 0 {
					t.Fatal("tool call leaked into ordinary prose")
				}
				if include && (len(manifest.Candidates) != 1 || !strings.Contains(manifest.Candidates[0].Preview, "echo RECORDED_ONLY") || !strings.Contains(manifest.Candidates[0].Preview, "bash")) {
					t.Fatalf("tool invocation missing: %+v", manifest.Candidates)
				}
			}
		})
	}
}

func TestReplayMixedClaudeProseKeepsToolArgumentsOptional(t *testing.T) {
	body := []byte(`{"message":{"content":[{"type":"text","text":"Checking the result."},{"type":"tool_use","name":"bash","input":{"command":"echo RECORDED_ONLY"}}]}}`)
	for _, include := range []bool{false, true} {
		scanner := NewEvidenceScanner("synthetic", "claude", Selection{MaxRecords: 10, MaxChars: 1024, IncludeTools: include})
		scanner.Observe("assistant", "assistant", body, time.Time{})
		rows := scanner.Manifest().Candidates
		if len(rows) != 1 || !strings.Contains(rows[0].Preview, "Checking the result.") || strings.Contains(rows[0].Preview, "RECORDED_ONLY") != include {
			t.Fatalf("mixed record: %+v", rows)
		}
	}
}
