package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestProxyRejectsNonLoopbackAndCredentials(t *testing.T) {
	if err := validLoopbackAddress("127.0.0.1:8088"); err != nil {
		t.Fatal(err)
	}
	if err := validLoopbackAddress("0.0.0.0:8088"); err == nil {
		t.Fatal("proxy accepted a non-loopback listen address")
	}
	if _, err := targetURL("http://user:pass@example.invalid"); err == nil {
		t.Fatal("proxy accepted target credentials")
	}
}

func TestProxyForwardsAndReportsStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("synthetic-upstream"))
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := &metrics{}
	proxy := httptest.NewServer(proxyHandler(target, 2e9, m))
	defer proxy.Close()

	response, err := http.Get(proxy.URL + "/record")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	status, err := http.Get(proxy.URL + "/midden/status")
	if err != nil {
		t.Fatal(err)
	}
	status.Body.Close()
	if m.Requests.Load() != 1 {
		t.Fatalf("proxy did not record one forwarded request: %+v", m.Requests.Load())
	}
}

func TestProxyInjectsPackAndLogsSanitizedTelemetry(t *testing.T) {
	tmp := t.TempDir()
	packPath := filepath.Join(tmp, "pack.json")
	fixture := core.ContextPack{Schema: core.ContextPackSchema, Collection: "eval-collection", PrivacyTier: "public",
		TokenBudget: 128, EstimatedTokens: 24, RecordsSelected: 1,
		Records: []core.ContextRecord{{ID: "claude:s1:0", Text: "Use path-salted SessionKey to prevent cross-store collisions."}}}
	fixture.RepeatKey, _ = fixture.ComputeRepeatKey()
	rawPack, _ := json.Marshal(fixture)
	if err := os.WriteFile(packPath, rawPack, 0600); err != nil {
		t.Fatal(err)
	}
	pack, err := loadPack(packPath)
	if err != nil {
		t.Fatal(err)
	}

	var received map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &received)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer upstream.Close()

	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(tmp, "telemetry.jsonl")
	m := &metrics{}
	proxy := httptest.NewServer(proxyHandlerWithOptions(target, 2e9, m, pack, &telemetryLogger{Path: logPath}))
	defer proxy.Close()

	reqBody := `{"model":"test","messages":[{"role":"user","content":"how does dedupe work?"}]}`
	req, _ := http.NewRequest(http.MethodPost, proxy.URL+"/v1/chat/completions", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer super-secret-upstream-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	msgs, ok := received["messages"].([]any)
	if !ok || len(msgs) != 2 {
		t.Fatalf("expected injected system pack + user message, got: %#v", received)
	}
	sysMsg := msgs[0].(map[string]any)
	if sysMsg["role"] != "system" || !strings.Contains(sysMsg["content"].(string), "SessionKey") {
		t.Fatalf("pack was not injected into system message: %#v", sysMsg)
	}
	if strings.Contains(sysMsg["content"].(string), fixture.Collection) {
		t.Fatal("the upstream message included the local collection path")
	}
	if m.PackInjected.Load() != 1 {
		t.Fatalf("expected pack_injected=1, got %d", m.PackInjected.Load())
	}

	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logBytes), "super-secret-upstream-token") {
		t.Fatal("telemetry log leaked Authorization header")
	}
	var entry telemetryEntry
	if err := json.Unmarshal(bytes.TrimSpace(logBytes), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Status != 200 || !entry.PackInjected || entry.PackTokens != 24 || entry.ResponseBytes == 0 {
		t.Fatalf("unexpected telemetry entry: %+v", entry)
	}
}
