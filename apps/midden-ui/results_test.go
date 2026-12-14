package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResultProjectionKeepsOnlyConfirmedReferences(t *testing.T) {
	view := "v-" + strings.Repeat("a", 64)
	record := "claude:example:2@0-30"
	payload := func(tool string, failed, async bool, returned string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"tool": tool, "arguments": map[string]string{"path": "files/draft.md"},
			"context": map[string]any{"inbound": map[string]string{"chat_id": "web:one", "message_id": "turn-one"}},
			"result":  map[string]any{"for_llm": returned, "is_error": failed, "async": async}})
		return b
	}
	raw := `{"schema":"midden.source-view/v1","view_id":"` + view + `","records":[{"id":"` + record + `","text":"private body","reference":{"view_id":"` + view + `"}}]}`
	projected := projectToolResult(payload("mcp_midden-core_midden_read", false, false, raw))
	var report referenceReport
	if json.Unmarshal(projected, &report) != nil || len(report.Refs) != 1 || report.Refs[0].Record != record ||
		report.Refs[0].View != view || report.ChatID != "web:one" || report.TurnID != "turn-one" || strings.Contains(string(projected), "private body") {
		t.Fatalf("unexpected projection %s", projected)
	}
	for _, invalid := range []json.RawMessage{payload("exec", false, false, raw), payload("mcp_other_midden_read", false, false, raw),
		payload("mcp_midden-core_midden_read", true, false, raw), payload("mcp_midden-core_midden_read", false, true, raw),
		payload("mcp_midden-core_midden_read", false, false, "Saved somewhere")} {
		if got := projectToolResult(invalid); got != nil {
			t.Errorf("unconfirmed result: %s", got)
		}
	}
}

func TestFileHookBindsTheWrittenBytesOrConfirmedLocalDelivery(t *testing.T) {
	turn := map[string]any{"inbound": map[string]string{"chat_id": "web:one", "message_id": "first"}}
	content := "copy as written\r\n"
	args := map[string]any{"path": "files/copy.md", "content": content}
	result := map[string]any{"for_llm": "File written: files/copy.md"}
	project := func(tool string) []resultRef {
		params, _ := json.Marshal(map[string]any{"tool": tool, "arguments": args, "context": turn, "result": result})
		output := projectToolResult(params)
		if strings.Contains(string(output), content) {
			t.Fatal("file contents in the reference report")
		}
		var report referenceReport
		_ = json.Unmarshal(output, &report)
		return report.Refs
	}
	if refs := project("write_file"); len(refs) != 1 || refs[0].Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) {
		t.Fatal("the reported write did not bind the exact decoded bytes", refs)
	}
	result["for_llm"] = "Some file was written"
	if project("write_file") != nil || project("send_file") != nil || project("edit_file") != nil || project("append_file") != nil {
		t.Fatal("unconfirmed file operation yielded a link")
	}
	result["for_llm"] = "File edited: files/copy.md.extra"
	if project("edit_file") != nil {
		t.Fatal("edit confirmation belonged to a different file")
	}
	result["for_llm"] = "Appended to files/copy.md"
	if refs := project("append_file"); len(refs) != 1 || refs[0].Path != args["path"] {
		t.Fatal("appended file was not linked")
	}
	result["media"] = []string{"media://synthetic"}
	if refs := project("send_file"); len(refs) != 1 || refs[0].Path != args["path"] {
		t.Fatal("a confirmed local delivery lost its reference")
	}
	args["to"] = "another conversation"
	if project("send_file") != nil {
		t.Fatal("a redirected delivery yielded a local result")
	}
}

func TestResultCollectionChecksTheRecordsNotJustTheManifest(t *testing.T) {
	app := coreApp(t)
	view := expectCore(t, app, "POST", "/api/core/views", map[string]any{"tool": "claude", "session": fixtureSession}, 200)
	pack := expectCore(t, app, "POST", "/api/core/collect", map[string]any{"views": []string{view["view_id"].(string)}, "out": "sources"}, 200)
	s, _ := app.NewSession("collected")
	app.sessions[s.ID].Outcomes = []TurnOutcome{{TurnID: "one", Status: "completed", References: []resultRef{
		{Kind: "collection", Path: "sources", Digest: pack["records_digest"].(string)}, {Kind: "unknown"}}}}
	target := "/api/sessions/" + s.ID + "/result?turn=one&index="
	expectCore(t, app, "GET", target+"0", nil, 200)
	expectCore(t, app, "GET", target+"1", nil, 409)
	writeTestFile(t, filepath.Join(app.paths.Files, "sources", "records.jsonl"), "changed")
	expectCore(t, app, "GET", target+"0", nil, 409)
}

func TestMCPExportsReopenInFilesAndRejectChanges(t *testing.T) {
	app := newTestApp(t)
	s, _ := app.NewSession("exports")
	for _, tc := range []struct{ tool, out, manifest, metadata string }{
		{"flow_bundle", "flows", "flows/flow-bundle.json", ""},
		{"corpus_export", "corpus", "corpus/manifest.json", ""},
		{"context_pack", "packs/context.json", "", ""},
		{"replay", "clips/session.cast", "", "clips/session.cast.replay.json"},
		{"video_plan", "plans/plan.json", "", "plans/plan.json.video.json"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			app.active = &activeTurn{ID: tc.tool, SessionID: s.ID}
			defer func() { app.active = nil }()
			app.sessions[s.ID].Outcomes = []TurnOutcome{{TurnID: tc.tool, Status: "running"}}
			files := []string{tc.out}
			if tc.manifest != "" {
				files = []string{tc.manifest}
			} else if tc.metadata != "" {
				files = append(files, tc.metadata)
			}
			for _, name := range files {
				writeTestFile(t, filepath.Join(app.paths.Files, name), "original export")
			}
			body, _ := json.Marshal(map[string]string{"path": tc.out, "manifest": tc.manifest, "metadata": tc.metadata})
			params, _ := json.Marshal(map[string]any{"tool": "mcp_midden-core_midden_" + tc.tool,
				"arguments": map[string]string{"out": tc.out},
				"context":   map[string]any{"inbound": map[string]string{"chat_id": "web:" + s.ID, "message_id": tc.tool}},
				"result":    map[string]string{"for_llm": string(body)}})
			var report referenceReport
			if json.Unmarshal(projectToolResult(params), &report) != nil {
				t.Fatal("export produced no result")
			}
			app.observeReferences(report)
			for i, name := range files {
				target := fmt.Sprintf("/api/sessions/%s/result?turn=%s&index=%d", s.ID, tc.tool, i)
				ref := expectCore(t, app, "GET", target, nil, 200)
				if ref["kind"] != "file" || ref["path"] != name {
					t.Fatal("wrong export", ref)
				}
				writeTestFile(t, filepath.Join(app.paths.Files, name), "modified")
				expectCore(t, app, "GET", target, nil, 409)
			}
		})
	}
}

func TestSelectingMediaFingerprintsBytesWithoutCopyingThemIntoChat(t *testing.T) {
	app := newTestApp(t)
	raw := bytes.Repeat([]byte{0, 0xff}, (1<<19)+1)
	if err := os.WriteFile(filepath.Join(app.paths.Files, "media.bin"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	expectCore(t, app, "GET", "/api/file?path=media.bin", nil, 400) // too large for text preview
	ref := expectCore(t, app, "GET", "/api/file/fingerprint?path=media.bin", nil, 200)
	if ref["path"] != "media.bin" || ref["sha256"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || len(ref) != 2 {
		t.Fatal("fingerprint must identify the selected binary without returning its content")
	}
	expectCore(t, app, "GET", "/api/file/fingerprint?path=../outside", nil, 400)
}

func TestResultBelongsToTheConfirmedTurnAndVersion(t *testing.T) {
	app, chat, gate := chatApp(t)
	s, _ := app.NewSession("first")
	id, err := app.StartTurn(s.ID, "Please make a note.")
	if err != nil {
		t.Fatal(err)
	}
	waitFrame(t, gate)
	name := filepath.Join(app.paths.Files, "draft.md")
	if err := os.WriteFile(name, []byte("first version"), 0600); err != nil {
		t.Fatal(err)
	}
	report := referenceReport{ChatID: "web:" + s.ID, TurnID: id, Refs: []resultRef{{Kind: "file", Path: "files/draft.md"}}}
	wrong := report
	wrong.ChatID = "web:not-this-chat"
	app.observeReferences(wrong)
	wrong = report
	wrong.TurnID = "previous"
	app.observeReferences(wrong)
	otherWrite := report
	otherWrite.Refs = []resultRef{{Kind: "file", Path: "files/draft.md", Digest: strings.Repeat("0", 64)}}
	app.observeReferences(otherWrite)
	got, _ := app.Session(s.ID)
	if len(got.Outcomes[0].References) != 0 {
		t.Fatal("late or foreign reference attached")
	}
	app.observeReferences(report)
	app.observeReferences(report)
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: report.ChatID, MessageID: id, Payload: map[string]any{"Status": "completed", "FinalContent": "Ready."}})
	app.wg.Wait()
	app.observeReferences(report)
	got, _ = app.Session(s.ID)
	refs := got.Outcomes[0].References
	if len(refs) != 1 || refs[0].Path != "draft.md" || len(refs[0].Digest) != 64 {
		t.Fatalf("saved references: %+v", refs)
	}
	reopened, err := NewApp(app.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	saved, err := reopened.Session(s.ID)
	if err != nil || len(saved.Outcomes[0].References) != 1 || saved.Outcomes[0].References[0] != refs[0] {
		t.Fatal("restart lost the turn's result")
	}
	if err := os.WriteFile(name, []byte("later version"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.checkResultFile(refs[0]); err == nil {
		t.Fatal("changed file offered as the original version")
	}
	for _, path := range []string{"/api/file", "/preview", "/download"} {
		if res := callCore(t, app, "GET", path+"?path=draft.md&sha256="+refs[0].Digest, nil); res.status != 409 || strings.Contains(string(res.body), "later version") {
			t.Fatalf("%s served a stale version: status %d", path, res.status)
		}
	}
	if _, err := app.confirmFile("outside.md"); err == nil {
		t.Fatal("accepted file outside the person's files")
	}
}

func TestResultRetainsLaterEvidenceFromMultipleReadsWithoutRetargeting(t *testing.T) {
	app, chat, gate := chatApp(t)
	s, _ := app.NewSession("many results")
	id, err := app.StartTurn(s.ID, "Compare the earlier and later decisions.")
	if err != nil {
		t.Fatal(err)
	}
	waitFrame(t, gate)
	view := "v-" + strings.Repeat("a", 64)
	var records []map[string]any
	for i := 0; i < 14; i++ {
		records = append(records, map[string]any{"id": fmt.Sprintf("copilot:a:%d@0-100", i), "reference": map[string]string{"view_id": view}})
	}
	for _, batch := range [][]map[string]any{records[:8], records[7:]} {
		body, _ := json.Marshal(map[string]any{"records": batch})
		params, _ := json.Marshal(map[string]any{"tool": "mcp_midden-core_midden_search",
			"context": map[string]any{"inbound": map[string]string{"chat_id": "web:" + s.ID, "message_id": id}},
			"result":  map[string]string{"for_llm": string(body)}})
		var report referenceReport
		if err := json.Unmarshal(projectToolResult(params), &report); err != nil {
			t.Fatal(err)
		}
		app.observeReferences(report)
	}
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + s.ID, MessageID: id,
		Payload: map[string]any{"Status": "completed", "FinalContent": "See `copilot:a:13@0-100`."}})
	app.wg.Wait()
	saved, _ := app.Session(s.ID)
	refs := saved.Outcomes[0].References
	if len(refs) != len(records) || refs[0].Record != records[0]["id"] || refs[13].Record != records[13]["id"] {
		t.Fatalf("lost or retargeted records: %v", refs)
	}
}

func TestRevertingAnEditInOneTurnKeepsTheFinalVersionLast(t *testing.T) {
	app := newTestApp(t)
	s, _ := app.NewSession("revision")
	app.active = &activeTurn{ID: "edit", SessionID: s.ID}
	defer func() { app.active = nil }()
	app.sessions[s.ID].Outcomes = []TurnOutcome{{TurnID: "edit", Status: "running"}}
	for _, body := range []string{"original", "changed", "original", "original"} {
		writeTestFile(t, filepath.Join(app.paths.Files, "note.md"), body)
		app.observeReferences(referenceReport{ChatID: "web:" + s.ID, TurnID: "edit",
			Refs: []resultRef{{Kind: "file", Path: "files/note.md"}}})
	}
	refs := app.sessions[s.ID].Outcomes[0].References
	if len(refs) != 3 || refs[0] != refs[2] || refs[1] == refs[2] || app.checkResultFile(refs[2]) != nil {
		t.Fatal("duplicate, lost or stale last version", refs)
	}
}

func TestStoppedTurnDoesNotAdoptALateFile(t *testing.T) {
	app, chat, gate := chatApp(t)
	s, _ := app.NewSession("cancelled")
	id, err := app.StartTurn(s.ID, "Start a note")
	if err != nil {
		t.Fatal(err)
	}
	waitFrame(t, gate)
	writeTestFile(t, filepath.Join(app.paths.Files, "note.md"), "already written")
	if err := app.Cancel(id); err != nil {
		t.Fatal(err)
	}
	app.observeReferences(referenceReport{ChatID: "web:" + s.ID, TurnID: id, Refs: []resultRef{{Kind: "file", Path: "files/note.md"}}})
	waitFrame(t, gate)
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + s.ID, MessageID: id, Payload: map[string]any{"Status": "cancelled"}})
	app.wg.Wait()
	saved, _ := app.Session(s.ID)
	if got := saved.Outcomes[0]; got.Status != "cancelled" || len(got.References) != 0 {
		t.Fatalf("cancelled turn: %+v", got)
	}
	if text := readTestFile(t, filepath.Join(app.paths.Files, "note.md")); text != "already written" {
		t.Fatal("cancellation removed already written work")
	}
}
