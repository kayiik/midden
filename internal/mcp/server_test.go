package mcp

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/harness"
)

type client struct {
	input   *io.PipeWriter
	decoder *json.Decoder
	done    chan error
}

func newClient(t *testing.T, run Runner) *client {
	t.Helper()
	in, write := io.Pipe()
	read, out := io.Pipe()
	c := &client{input: write, decoder: json.NewDecoder(read), done: make(chan error, 1)}
	go func() { c.done <- Serve(context.Background(), in, out, run, "test", time.Second); out.Close() }()
	t.Cleanup(func() {
		write.Close()
		select {
		case err := <-c.done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("MCP did not stop")
		}
		read.Close()
	})
	return c
}

func (c *client) send(t *testing.T, method string, id any, params any) {
	t.Helper()
	request := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if id != nil {
		request["id"] = id
	}
	if err := json.NewEncoder(c.input).Encode(request); err != nil {
		t.Fatal(err)
	}
}

func (c *client) receive(t *testing.T) map[string]any {
	t.Helper()
	var response map[string]any
	if err := c.decoder.Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response["jsonrpc"] != "2.0" {
		t.Fatalf("invalid response: %v", response)
	}
	return response
}

func (c *client) initialize(t *testing.T) {
	c.send(t, "initialize", 1, map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "fixture", "version": "1"}})
	if response := c.receive(t); response["error"] != nil {
		t.Fatalf("initialize: %v", response)
	}
	c.send(t, "notifications/initialized", nil, map[string]any{})
}

func TestMCPInitializationToolDiscoveryAndStructuredResult(t *testing.T) {
	c := newClient(t, func(_ context.Context, args []string) ([]byte, error) {
		if strings.Join(args, " ") != "ls --json --tool=codex --limit=2" {
			t.Errorf("arguments: %v", args)
		}
		return []byte(`{"sessions":[],"warnings":[]}`), nil
	})
	c.initialize(t)
	c.send(t, "tools/list", 2, map[string]any{})
	listed := c.receive(t)["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, raw := range listed {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"midden_list", "midden_read", "midden_collect", "midden_collection_read", "midden_collection_search", "midden_collection_verify", "midden_quote_check", "midden_share_safe", "midden_style", "midden_receipt", "midden_replay"} {
		if !names[name] {
			t.Errorf("missing %s", name)
		}
	}
	c.send(t, "tools/call", 3, map[string]any{"name": "midden_list", "arguments": map[string]any{"tool": "codex", "limit": 2}})
	result := c.receive(t)["result"].(map[string]any)
	if result["isError"] != false || len(result["structuredContent"].(map[string]any)["sessions"].([]any)) != 0 {
		t.Fatalf("result: %v", result)
	}
}

func TestMCPRejectsUnknownArgumentsAndPreservesFlagLikeText(t *testing.T) {
	if _, err := Arguments("midden_style", json.RawMessage(`{"file":"../kernel/auth.json"}`)); err == nil {
		t.Fatal("the style MCP tool accepted an arbitrary file to disclose")
	}
	if _, err := Arguments("midden_share_safe", json.RawMessage(`{"paths":[]}`)); err == nil {
		t.Fatal("empty sharing scan was accepted")
	}
	for _, raw := range []string{`{"query":"x","command":"rm"}`, `{"query":null}`, `{"query":"x","limit":0}`, `{"query":"x","tool":"unknown"}`} {
		if _, err := Arguments("midden_find", json.RawMessage(raw)); err == nil {
			t.Fatalf("invalid arguments accepted: %s", raw)
		}
	}
	args, err := Arguments("midden_find", json.RawMessage(`{"query":"--all","workspace":"a; b"}`))
	if err != nil || strings.Join(args, "|") != "find|--json|--workspace=a; b|--|--all" {
		t.Fatalf("argv %v, %v", args, err)
	}
	if _, err := Arguments("midden_read", json.RawMessage(`{"session":"missing-tool"}`)); err == nil {
		t.Fatal("read silently widened its source")
	}
	for _, raw := range []string{`{"out":"x.cast"}`, `{"out":"x.cast","session":"missing-tool"}`, `{"out":"x.cast","collection":"sources","view":"v-fixture"}`} {
		if _, err := Arguments("midden_replay", json.RawMessage(raw)); err == nil {
			t.Fatalf("ambiguous replay: %s", raw)
		}
	}
	if args, err := Arguments("midden_replay", json.RawMessage(`{"collection":"a; b","out":"new.cast","limit":2}`)); err != nil || strings.Join(args, "|") != "replay|--json|--collection=a; b|--out=new.cast|--limit=2" {
		t.Fatalf("replay argv: %v, %v", args, err)
	}
}

func TestMCPCollectionToolsUseFixedPagedArgv(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"midden_collection_read", `{"collection":"evidence pack","offset":1,"limit":2,"records":["r-1","r-2"]}`,
			"collection|read|--json|--offset=1|--limit=2|--record=r-1|--record=r-2|--|evidence pack"},
		{"midden_collection_search", `{"collection":"evidence pack","query":"--literal","offset":2,"limit":3}`,
			"collection|search|--json|--query=--literal|--offset=2|--limit=3|--|evidence pack"},
		{"midden_collection_verify", `{"collection":"evidence pack"}`,
			"collection|verify|--json|--|evidence pack"},
	}
	for _, tc := range tests {
		args, err := Arguments(tc.name, json.RawMessage(tc.input))
		if err != nil || strings.Join(args, "|") != tc.want {
			t.Errorf("%s argv %v, %v; want %s", tc.name, args, err, tc.want)
		}
	}
	for _, tc := range []struct {
		name, input string
	}{
		{"midden_collection_read", `{}`},
		{"midden_collection_read", `{"collection":"sources","limit":0}`},
		{"midden_collection_read", `{"collection":"sources","unknown":true}`},
		{"midden_collection_search", `{"collection":"sources","query":" "}`},
		{"midden_collection_search", `{"collection":"sources","query":"needle","offset":-1}`},
		{"midden_collection_verify", `{"collection":"sources","record":"r","quote":"words"}`},
	} {
		if _, err := Arguments(tc.name, json.RawMessage(tc.input)); err == nil {
			t.Errorf("%s accepted invalid input %s", tc.name, tc.input)
		}
	}
}

func TestBuilderToolsRequireLocalPathsAndBoundedOptions(t *testing.T) {
	for name, raw := range map[string]string{
		"midden_skill_bundle":  `{"collection":"evidence","name":"review","skills":"elsewhere","out":"preview"}`,
		"midden_flow_bundle":   `{"collection":"evidence","intent":"../elsewhere.json","out":"review"}`,
		"midden_context_pack":  `{"collection":"evidence","budget":0,"out":"context.json"}`,
		"midden_corpus_export": `{"collection":"evidence","out":"../corpus"}`,
	} {
		if _, err := Arguments(name, json.RawMessage(raw)); err == nil {
			t.Errorf("%s accepted invalid builder input", name)
		}
	}
}

func TestMCPUsesActiveCustomHarnessProfiles(t *testing.T) {
	t.Cleanup(func() { _ = harness.ResetBuiltins() })
	dir := t.TempDir()
	gemini := `{"schema":"midden.harness-profile/v1","tool":"gemini","display_name":"Gemini CLI","driver":"jsonl-tree","discovery":{"default_root":"~/.gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	sqlite := `{"schema":"midden.harness-profile/v1","tool":"sqlite-custom","display_name":"Unsupported SQLite","driver":"sqlite-store","discovery":{"env_var":"MIDDEN_SQLITE_CUSTOM_DB"}}`
	if err := os.WriteFile(filepath.Join(dir, "gemini.json"), []byte(gemini), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sqlite-custom.json"), []byte(sqlite), 0600); err != nil {
		t.Fatal(err)
	}
	if err := harness.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	var enum []string
	for _, listed := range ToolList() {
		if listed["name"] != "midden_read" {
			continue
		}
		schema := listed["inputSchema"].(map[string]any)
		properties := schema["properties"].(map[string]any)
		enum, _ = properties["tool"].(map[string]any)["enum"].([]string)
		break
	}
	has := func(name string) bool {
		for _, value := range enum {
			if value == name {
				return true
			}
		}
		return false
	}
	for _, name := range []string{"copilot", "claude", "opencode", "codex", "gemini"} {
		if !has(name) {
			t.Fatalf("active source %q missing from MCP enum: %v", name, enum)
		}
	}
	if has("sqlite-custom") {
		t.Fatalf("unsupported custom source in MCP enum: %v", enum)
	}
	args, err := Arguments("midden_read", json.RawMessage(`{"tool":"gemini","session":"gem_001","limit":2}`))
	if err != nil || strings.Join(args, "|") != "read|--json|--tool=gemini|--session=gem_001|--limit=2" {
		t.Fatalf("gemini arguments: %v, %v", args, err)
	}
	if _, err := Arguments("midden_read", json.RawMessage(`{"tool":"sqlite-custom","session":"missing"}`)); err == nil {
		t.Fatal("unsupported custom source was accepted")
	}
	if _, err := Arguments("midden_read", json.RawMessage(`{"tool":"unknown","session":"missing"}`)); err == nil {
		t.Fatal("unknown source was accepted")
	}
}

func TestMCPCancellationReachesTheRunningCall(t *testing.T) {
	started := make(chan struct{})
	c := newClient(t, func(ctx context.Context, _ []string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	c.initialize(t)
	c.send(t, "tools/call", "slow", map[string]any{"name": "midden_list", "arguments": map[string]any{}})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("call did not start")
	}
	c.send(t, "notifications/cancelled", nil, map[string]any{"requestId": "slow"})
	response := c.receive(t)
	if response["id"] != "slow" || response["error"].(map[string]any)["code"] != float64(-32800) {
		t.Fatalf("cancellation: %v", response)
	}
}
