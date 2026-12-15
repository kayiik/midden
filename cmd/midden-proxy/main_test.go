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
	"time"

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
		w.Header().Set("X-Received-URL", "http://"+r.Host+r.RequestURI)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("synthetic-upstream"))
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL + "/v1")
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
	if got, want := response.Header.Get("X-Received-URL"), target.String()+"/record"; got != want {
		t.Fatalf("upstream received %q, want %q", got, want)
	}
	status, err := http.Get(proxy.URL + "/midden/status")
	if err != nil {
		t.Fatal(err)
	}
	status.Body.Close()
	if m.Requests.Load() != 1 {
		t.Fatalf("proxy did not record one forwarded request: %+v", m.Requests.Load())
	}
}

func TestProxyNeverForwardsPartialBodies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = w.Write(body)
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	pack := &loadedPack{SystemPrompt: "verified evidence"}
	for _, tc := range []struct {
		name, contentType string
		pack              *loadedPack
		size, status      int
	}{
		{"large pass-through", "application/json", nil, 5 << 20, 200},
		{"large upload with pack", "application/octet-stream", pack, 5 << 20, 200},
		{"exact JSON limit", "application/json", pack, 4 << 20, 200},
		{"over JSON limit", "application/json; charset=utf-8", pack, 4<<20 + 1, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"value":"` + strings.Repeat("x", tc.size-12) + `"}`
			req := httptest.NewRequest(http.MethodPost, "/upload", io.NopCloser(strings.NewReader(body)))
			req.Header.Set("Content-Type", tc.contentType)
			out := httptest.NewRecorder()
			log := &telemetryLogger{Path: filepath.Join(t.TempDir(), "log.jsonl")}
			proxyHandlerWithOptions(target, 5*time.Second, &metrics{}, tc.pack, log).ServeHTTP(out, req)
			if out.Code != tc.status {
				t.Fatalf("got status %d, want %d", out.Code, tc.status)
			}
			if tc.status == 200 {
				if out.Body.String() != body {
					t.Fatalf("upstream received %d of %d bytes", out.Body.Len(), len(body))
				}
				raw, err := os.ReadFile(log.Path)
				var entry telemetryEntry
				if err != nil || json.Unmarshal(raw, &entry) != nil || entry.RequestBytes != int64(len(body)) {
					t.Fatalf("wrong request size in telemetry: %s (%v)", raw, err)
				}
			}
		})
	}
}

func TestProxyFlushesEventsWhileUpstreamIsOpen(t *testing.T) {
	const event = "data: first\n\n"
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, event)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(proxyHandler(target, 5*time.Second, &metrics{}))
	defer server.Close()
	defer close(release)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, len(event))
	if _, err = io.ReadFull(resp.Body, buf); err != nil || string(buf) != event {
		t.Fatalf("first event did not arrive while upstream was open: %q, %v", buf, err)
	}
}

func TestProxyInjectsAnthropicSystemWithoutChangingMessages(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, r.Body)
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	const messages = `[{"role":"user","content":"question"}]`
	const block = `{"type":"text","text":"existing","cache_control":{"type":"ephemeral"}}`
	for _, tc := range []struct {
		path, system, want string
	}{
		{"/v1/messages", "", `"evidence"`},
		{"/messages/", `"existing"`, `"evidence\n\nexisting"`},
		{"/gateway", `[` + block + `]`, `[{"type":"text","text":"evidence"},` + block + `]`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			body := `{"messages":` + messages + `,"id":9007199254740993`
			if tc.system != "" {
				body += `,"system":` + tc.system
			}
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body+"}"))
			req.Header.Set("Content-Type", "application/json")
			if tc.path == "/gateway" {
				req.Header.Set("Anthropic-Version", "2023-06-01")
			}
			m := &metrics{}
			out := httptest.NewRecorder()
			proxyHandlerWithOptions(target, 5*time.Second, m, &loadedPack{SystemPrompt: "evidence"}, nil).ServeHTTP(out, req)
			var received struct {
				Messages []map[string]string
				System   any
				ID       int64
			}
			if err := json.Unmarshal(out.Body.Bytes(), &received); err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(received.System)
			var want any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			expected, _ := json.Marshal(want)
			if !bytes.Equal(got, expected) || len(received.Messages) != 1 || received.Messages[0]["role"] != "user" ||
				received.Messages[0]["content"] != "question" || received.ID != 9007199254740993 || m.PackInjected.Load() != 1 {
				t.Fatalf("invalid Messages request: %s", out.Body.String())
			}
		})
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
