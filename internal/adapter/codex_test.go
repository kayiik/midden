package adapter

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
)

// Synthetic Codex CLI rollouts in the format versions 0.147.0 to 0.162.1
// write: {"timestamp", "type", "payload"} records under
// sessions/YYYY/MM/DD/rollout-<start>-<id>.jsonl.

const (
	codexMainID   = "01a10000-0000-7000-8000-000000000001"
	codexHelperID = "01a10000-0000-7000-8000-000000000002"
)

func codexRecordLine(t *testing.T, timestamp, kind string, payload map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"timestamp": timestamp, "type": kind, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw) + "\n"
}

func codexText(role, kind, text string) map[string]any {
	return map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": kind, "text": text}}}
}

// writeCodexRollout writes a rollout of id into root's sessions, dated 2026-10-12.
func writeCodexRollout(t *testing.T, root, id string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(root, "sessions", "2026", "10", "12")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-10-12T15-30-05-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// codexWorkspace is where the synthetic sessions ran: outside the temporary
// folder, whose sessions Midden takes for test runs.
var codexWorkspace = filepath.Join(string(filepath.Separator)+"synthetic", "release-work")

var codexImage = "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("synthetic-png-bytes"))

// codexMainRollout is a person's session: injected instructions and
// context before what they typed, a tool call and its output, the
// assistant's commentary and answer, the event_msg copies the CLI keeps for
// display, and its running token totals.
func codexMainRollout(t *testing.T, workspace string) []string {
	ts := "2026-10-12T21:30:05.000Z"
	return []string{
		codexRecordLine(t, ts, "session_meta", map[string]any{"id": codexMainID, "session_id": codexMainID, "timestamp": ts, "cwd": workspace,
			"originator": "codex-tui", "cli_version": "0.162.1", "source": "cli", "model_provider": "openai", "base_instructions": "Synthetic base instructions."}),
		// A fork keeps the session it came from, described by another session_meta.
		codexRecordLine(t, ts, "session_meta", map[string]any{"id": "01a10000-0000-7000-8000-0000000000ff", "cwd": "/elsewhere", "cli_version": "0.147.0", "source": "cli"}),
		codexRecordLine(t, ts, "turn_context", map[string]any{"cwd": workspace, "model": "synthetic-model", "turn_id": "turn-1"}),
		codexRecordLine(t, ts, "response_item", codexText("developer", "input_text", "<permissions instructions>Synthetic developer instructions.</permissions instructions>")),
		codexRecordLine(t, ts, "response_item", codexText("user", "input_text", "# AGENTS.md instructions for "+workspace+"\n\n<INSTRUCTIONS>Synthetic agent rules.</INSTRUCTIONS>")),
		codexRecordLine(t, ts, "response_item", codexText("user", "input_text", "<environment_context>\n  <cwd>"+workspace+"</cwd>\n</environment_context>")),
		codexRecordLine(t, ts, "response_item", map[string]any{"type": "message", "role": "user", "content": []any{
			map[string]any{"type": "input_text", "text": "Summarise why the synthetic release pipeline failed."},
			map[string]any{"type": "input_image", "image_url": codexImage}}}),
		codexRecordLine(t, ts, "event_msg", map[string]any{"type": "item_completed", "item": map[string]any{"type": "UserMessage", "content": []any{map[string]any{"type": "text", "text": "Summarise why the synthetic release pipeline failed."}}}}),
		codexRecordLine(t, ts, "response_item", map[string]any{"type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": "Synthetic private reasoning."}}}),
		codexRecordLine(t, ts, "response_item", map[string]any{"type": "custom_tool_call", "name": "exec", "call_id": "call-1", "input": "git log --oneline -3"}),
		codexRecordLine(t, ts, "response_item", map[string]any{"type": "custom_tool_call_output", "call_id": "call-1", "output": "synthetic tool output: checksum mismatch"}),
		codexRecordLine(t, ts, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": map[string]any{
			"input_tokens": 1000, "cached_input_tokens": 600, "output_tokens": 50, "reasoning_output_tokens": 10, "total_tokens": 1050}}}),
		codexRecordLine(t, ts, "response_item", map[string]any{"type": "message", "role": "assistant", "phase": "commentary",
			"content": []any{map[string]any{"type": "output_text", "text": "Checking the release log first."}}}),
		codexRecordLine(t, ts, "event_msg", map[string]any{"type": "token_count", "info": nil}),
		codexRecordLine(t, ts, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": map[string]any{
			"input_tokens": 3000, "cached_input_tokens": 2000, "cache_write_input_tokens": 100, "output_tokens": 150, "reasoning_output_tokens": 30, "total_tokens": 3150}}}),
		// A repeated report of the same totals is no new model call.
		codexRecordLine(t, ts, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": map[string]any{
			"input_tokens": 3000, "cached_input_tokens": 2000, "cache_write_input_tokens": 100, "output_tokens": 150, "reasoning_output_tokens": 30, "total_tokens": 3150}}}),
		codexRecordLine(t, "2026-10-12T21:31:00.000Z", "response_item", map[string]any{"type": "message", "role": "assistant", "phase": "final_answer",
			"content": []any{map[string]any{"type": "output_text", "text": "The pipeline failed because the archive checksum changed after signing."}}}),
		codexRecordLine(t, "2026-10-12T21:31:00.000Z", "event_msg", map[string]any{"type": "task_complete", "duration_ms": 55000, "last_agent_message": "The pipeline failed because the archive checksum changed after signing."}),
	}
}

func TestCodexListsSessionsFromTheirRollouts(t *testing.T) {
	root, workspace := t.TempDir(), codexWorkspace
	main := writeCodexRollout(t, root, codexMainID, codexMainRollout(t, workspace)...)
	// A helper agent's session: Codex ran it for another, so it is automated.
	ts := "2026-10-12T21:40:00.000Z"
	writeCodexRollout(t, root, codexHelperID,
		codexRecordLine(t, ts, "session_meta", map[string]any{"id": codexHelperID, "timestamp": ts, "cwd": workspace, "cli_version": "0.160.0",
			"source": map[string]any{"subagent": map[string]any{"other": "guardian"}}}),
		codexRecordLine(t, ts, "response_item", codexText("user", "input_text", "Review the planned action for the release pipeline.")))
	// Neither an unrelated file nor an empty rollout is a session.
	if err := os.WriteFile(filepath.Join(root, "sessions", "2026", "10", "12", "notes.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeCodexRollout(t, root, "01a10000-0000-7000-8000-000000000003")

	codex := &Codex{Root: root}
	if !codex.Available() {
		t.Fatal("a Codex store with sessions is not available")
	}
	sessions, err := codex.Sessions(core.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions without the automated one = %+v", sessions)
	}
	s := sessions[0]
	if s.Tool != core.ToolCodex || s.ID != codexMainID || s.Dir != filepath.Clean(workspace) || s.TranscriptPath != main ||
		s.Title != "Summarise why the synthetic release pipeline failed." || s.Version != "0.162.1" || s.Noise ||
		s.Created.UTC().Format("2006-01-02T15:04:05Z") != "2026-10-12T21:30:05Z" || s.Bytes == 0 {
		t.Fatalf("session = %+v", s)
	}
	all, err := codex.Sessions(core.Scope{IncludeNoise: true})
	if err != nil || len(all) != 2 {
		t.Fatalf("every session = %+v, %v", all, err)
	}
	for _, session := range all {
		if session.ID == codexHelperID && (!session.Noise || session.Version != "0.160.0") {
			t.Fatalf("the helper agent's session = %+v", session)
		}
	}
	if got := codex.ResumeCmd(s, ""); got != "codex resume "+codexMainID {
		t.Fatalf("resume = %q", got)
	}
	if got := codex.ResumeCmd(s, "Carry on"); got != "codex resume "+codexMainID+" 'Carry on'" {
		t.Fatalf("resume with an instruction = %q", got)
	}
}

func TestCodexSaysWhenARolloutCantBeIdentified(t *testing.T) {
	root := t.TempDir()
	writeCodexRollout(t, root, codexMainID, "not a rollout\n")
	if _, err := (&Codex{Root: root}).Sessions(core.Scope{IncludeNoise: true}); err == nil {
		t.Fatal("a rollout without its session_meta must make the inventory partial, not falsely complete")
	}
}

// A brief, the records and the usage of a Codex session come from what the
// person typed and the assistant answered, without what Codex injected or
// repeated for its display.
func TestCodexReadsTheConversationAndItsUsage(t *testing.T) {
	root, workspace := t.TempDir(), codexWorkspace
	path := writeCodexRollout(t, root, codexMainID, codexMainRollout(t, workspace)...)
	codex := &Codex{Root: root}
	session := core.Session{Tool: core.ToolCodex, ID: codexMainID, Dir: workspace, TranscriptPath: path}

	harvest, err := codex.Harvest(session, 10)
	if err != nil {
		t.Fatal(err)
	}
	if harvest.Goal == nil || harvest.Goal.Text != "Summarise why the synthetic release pipeline failed." || harvest.UserTurns != 1 ||
		len(harvest.Recent) != 3 || harvest.LastAssistant == nil || !strings.Contains(harvest.LastAssistant.Text, "checksum changed") {
		t.Fatalf("harvest = %+v", harvest)
	}

	read := func(includeTools bool) []assay.Record {
		manifest, err := codex.ReadEvidence(session, assay.Selection{MaxRecords: 32, MaxChars: 400, IncludeTools: includeTools})
		if err != nil {
			t.Fatal(err)
		}
		return manifest.Candidates
	}
	var conversation []string
	for _, record := range read(false) {
		conversation = append(conversation, record.Role+": "+record.Preview)
	}
	want := []string{
		"user: Summarise why the synthetic release pipeline failed.",
		"assistant: Checking the release log first.",
		"assistant: The pipeline failed because the archive checksum changed after signing.",
	}
	if strings.Join(conversation, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records = %q, want %q", conversation, want)
	}
	tools := map[string]string{}
	for _, record := range read(true) {
		tools[record.Kind] = record.Preview
	}
	if tools["response_item.custom_tool_call"] != "git log --oneline -3" ||
		tools["response_item.custom_tool_call_output"] != "synthetic tool output: checksum mismatch" {
		t.Fatalf("records with tools = %v", tools)
	}
	for kind, preview := range tools {
		if strings.Contains(preview, "Synthetic agent rules") || strings.Contains(preview, "Synthetic developer instructions") ||
			strings.Contains(preview, "Synthetic private reasoning") || strings.Contains(preview, "<environment_context>") {
			t.Fatalf("%s shows what Codex injected: %q", kind, preview)
		}
	}

	usage, err := codex.Usage(codexMainID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Model != "synthetic-model" || usage.Turns != 2 || usage.InputTokens != 1000 || usage.CacheRead != 2000 ||
		usage.CacheWrite != 100 || usage.OutputTokens != 150 || usage.Reasoning != 30 || usage.DurationMS != 55000 {
		t.Fatalf("usage = %+v", usage)
	}
	if _, err := codex.Usage("../" + codexMainID); err == nil {
		t.Fatal("a session id that isn't one was looked up")
	}
}

func TestCodexImagesTheMessagesCarryAreItsAssets(t *testing.T) {
	root, workspace := t.TempDir(), codexWorkspace
	lines := codexMainRollout(t, workspace)
	path := writeCodexRollout(t, root, codexMainID, lines...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	session := core.Session{Tool: core.ToolCodex, ID: codexMainID, Dir: workspace, TranscriptPath: path}
	boundary := assay.SourceView{Kind: "file-prefix-v1", Bytes: int64(len(raw)), Records: int64(len(lines))}
	read, err := (&Codex{Root: root}).ReadAssets(session, boundary, assetTestDigest(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Assets) != 1 || read.Assets[0].RecordIndex != 6 || read.Assets[0].Status != "embedded" ||
		read.Assets[0].MediaType != "image/png" || read.Assets[0].Bytes != int64(len("synthetic-png-bytes")) {
		t.Fatalf("assets = %+v, omissions %+v", read.Assets, read.Omissions)
	}
}
