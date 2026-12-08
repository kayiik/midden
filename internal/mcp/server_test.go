package mcp

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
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
	for _, name := range []string{"midden_list", "midden_read", "midden_collect", "midden_share_safe", "midden_style", "midden_receipt", "midden_replay"} {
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
