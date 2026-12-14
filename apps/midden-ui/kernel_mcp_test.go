package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestCoreMCPSettingsKeepOtherServersAndAnExplicitOptOut(t *testing.T) {
	core := filepath.Join(t.TempDir(), "core")
	writeTestFile(t, core, "synthetic executable marker")
	cfg, err := parseKernelConfig([]byte(`{"tools":{"mcp":{"enabled":false,"servers":{"other":{"enabled":true,"command":"other-program"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := configureCoreMCP(cfg, kernelSetup{Core: core, Workspace: t.TempDir(), CoreEnv: map[string]string{"MIDDEN_HOME": "synthetic-state"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := cfg.encode()
	var decoded struct {
		Tools struct {
			MCP struct {
				Enabled bool `json:"enabled"`
				Servers map[string]struct {
					Command string   `json:"command"`
					Args    []string `json:"args"`
				} `json:"servers"`
			} `json:"mcp"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Tools.MCP.Enabled || len(decoded.Tools.MCP.Servers) != 2 || decoded.Tools.MCP.Servers["other"].Command != "other-program" ||
		decoded.Tools.MCP.Servers["midden-core"].Command != core {
		t.Fatalf("MCP settings: %s", raw)
	}
}

func TestTheAppUsesCoreMCPTools(t *testing.T) {
	executable := os.Getenv("MIDDEN_TEST_KERNEL")
	if executable == "" {
		t.Skip("set MIDDEN_TEST_KERNEL for the real kernel/Core MCP boundary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	core := testCore(t)
	model, _ := kernelModel(t)
	opts := testOptions(t)
	opts.Kernel, opts.Core = executable, core
	opts.Skills = filepath.Join(t.TempDir(), "custom skills")
	skill := "---\nname: midden-check\ndescription: Review a fixture.\n---\nApp-configured skill.\n"
	writeTestFile(t, filepath.Join(opts.Skills, "midden-check", "SKILL.md"), skill)
	store := filepath.Join(t.TempDir(), "sources")
	writeTestFile(t, filepath.Join(store, "projects", "fixture", "mcp-app-fixture.jsonl"),
		`{"type":"user","version":"2.1.272","cwd":"/synthetic/work","timestamp":"2026-10-01T00:00:00Z","message":{"content":"Make a synthetic report."}}`+"\n")
	opts.SourceEnv = map[string]string{"MIDDEN_CLAUDE_ROOT": store, "MIDDEN_COPILOT_ROOT": "", "MIDDEN_CODEX_ROOT": "", "MIDDEN_OPENCODE_DB": ""}
	app, err := NewApp(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			t.Log("kernel output:", logTail(filepath.Join(app.paths.App, "kernel.log")))
			for _, path := range []string{filepath.Join(app.paths.App, "kernel.log"), filepath.Join(app.paths.Kernel, "logs", "gateway.log")} {
				if raw, err := os.ReadFile(path); err == nil {
					for _, line := range strings.Split(string(raw), "\n") {
						if strings.Contains(strings.ToLower(line), "mcp") {
							t.Log(line)
						}
					}
				}
			}
		}
		app.Close()
	}()
	storeTestModel(t, app, model.URL+"/v1", "")
	t.Setenv("MIDDEN_UI_TEST_KERNEL_HOOK", "1")
	setup := app.kernelSetup(os.Args[0])
	setup.Hook = []string{os.Args[0]}
	kernel, err := newKernelProcess(setup)
	if err != nil {
		t.Fatal(err)
	}
	app.attachKernel(kernel)
	kernel.Start()
	if err := kernel.waitReady(ctx); err != nil {
		t.Fatal(err)
	}
	// Gateway readiness does not imply its background MCP connections have
	// finished. Use the kernel's supported introspection command to await
	// that dependency boundary without sleeping or asking a model.
	port, token, _ := kernel.endpoint()
	conn, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/web/ws?session_id=mcp-readiness", port), http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	if err := conn.WriteJSON(map[string]any{"type": "message.send", "id": "inspect-mcp", "payload": map[string]any{"content": "/show mcp midden-core"}}); err != nil {
		t.Fatal(err)
	}
	for ready := false; !ready; {
		var frame struct {
			Type    string `json:"type"`
			Payload struct {
				Content string `json:"content"`
			} `json:"payload"`
		}
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatal("MCP did not become ready:", err)
		}
		if strings.Contains(frame.Payload.Content, "Active MCP tools") {
			ready = true
		}
		if frame.Payload.Content != "" && !ready {
			t.Log("MCP readiness:", frame.Payload.Content)
		}
	}
	events := watchEvents(app)
	s, _ := app.NewSession("MCP integration")
	if _, err := app.StartTurn(s.ID, "COREMCP"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(30 * time.Second)
	for done := false; !done; {
		select {
		case event := <-events:
			done = event.Type == "turn_done"
		case <-deadline:
			t.Fatal("the Core MCP call did not complete")
		}
	}
	conversation, _ := app.Session(s.ID)
	if conversation.Outcomes[0].Status != "completed" || !strings.Contains(conversation.Messages[len(conversation.Messages)-1].Content, "mcp-app-fixture") {
		t.Fatalf("MCP turn: %+v %+v", conversation.Outcomes, conversation.Messages)
	}
	writeTestFile(t, filepath.Join(app.paths.Files, "handout.md"), "The editable handout.")
	id, err := app.StartTurn(s.ID, "DELIVER-FIXTURE")
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, func(e Event) bool { return e.Type == "turn_done" && e.TurnID == id })
	result := expectCore(t, app, "GET", "/api/sessions/"+s.ID+"/result?turn="+id+"&index=0", nil, 200)
	if result["kind"] != "file" || result["path"] != "handout.md" {
		t.Fatalf("explicit delivery linked the display name or wrong file: %v", result)
	}
	content := expectCore(t, app, "GET", "/api/file?path=handout.md&sha256="+result["digest"].(string), nil, 200)
	if content["content"] != "The editable handout." {
		t.Fatal("delivered bytes do not match the saved workspace file")
	}
	initial := "/api/sessions/" + s.ID + "/result?turn=" + id + "&index=0"
	id, err = app.StartTurn(s.ID, "REVISE-FIXTURE")
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, func(e Event) bool { return e.Type == "turn_done" && e.TurnID == id })
	expectCore(t, app, "GET", initial, nil, 409)
	edited := expectCore(t, app, "GET", "/api/sessions/"+s.ID+"/result?turn="+id+"&index=0", nil, 200)
	if edited["path"] != "handout.md" || edited["digest"] == result["digest"] {
		t.Fatal("revision is not linked to its own version", edited)
	}
	content = expectCore(t, app, "GET", "/api/file?path=handout.md&sha256="+edited["digest"].(string), nil, 200)
	if content["content"] != "The revised handout." {
		t.Fatal("reopened the wrong file version", content)
	}

	// Import only the portable files, without the original store or view cache.
	author := coreApp(t)
	view := expectCore(t, author, "POST", "/api/core/views", map[string]any{"tool": "claude", "session": fixtureSession}, 200)
	expectCore(t, author, "POST", "/api/core/collect", map[string]any{"views": []string{view["view_id"].(string)}, "out": "sources"}, 200)
	for _, name := range []string{"manifest.json", "records.jsonl"} {
		writeTestFile(t, filepath.Join(app.paths.Files, "sources", name), readTestFile(t, filepath.Join(author.paths.Files, "sources", name)))
	}
	turnResult := func(t *testing.T, prompt string) string {
		t.Helper()
		id, err := app.StartTurn(s.ID, prompt)
		if err != nil {
			t.Fatal(err)
		}
		waitEvent(t, events, func(e Event) bool { return e.Type == "turn_done" && e.TurnID == id })
		return "/api/sessions/" + s.ID + "/result?turn=" + id + "&index=0"
	}
	t.Run("configured skill and manifest", func(t *testing.T) {
		target := turnResult(t, "PACKAGE-SKILL")
		if text := readTestFile(t, filepath.Join(app.paths.Files, "kit", "skill", "SKILL.md")); text != skill {
			t.Fatal("the assistant did not package the app's installed skill")
		}
		ref := expectCore(t, app, "GET", target, nil, 200)
		if ref["kind"] != "file" || ref["path"] != "kit/bundle.json" || ref["digest"] == "" {
			t.Fatal("missing kit manifest", ref)
		}
	})
	t.Run("portable record", func(t *testing.T) {
		target := turnResult(t, "PORTABLE-READ")
		ref := expectCore(t, app, "GET", target, nil, 200)
		entry, _ := ref["entry"].(map[string]any)
		if ref["path"] != "sources" || entry["id"] != ref["record"] || entry["text"] == nil {
			t.Fatal("the original record did not reopen from its collection", ref)
		}
		writeTestFile(t, filepath.Join(app.paths.Files, "sources", "records.jsonl"), "changed")
		expectCore(t, app, "GET", target, nil, 409)
	})
}
