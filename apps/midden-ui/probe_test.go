package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// recordingModelService is an OpenAI-compatible service that lists models,
// keeps the body of every chat request it gets, and answers each with
// answer, given the body and how many came before it.
func recordingModelService(t *testing.T, models []string, answer func(w http.ResponseWriter, body map[string]any, n int)) (*httptest.Server, func() []map[string]any) {
	t.Helper()
	var (
		mu     sync.Mutex
		bodies []map[string]any
	)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			data := []map[string]string{}
			for _, id := range models {
				data = append(data, map[string]string{"id": id, "object": "model"})
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		n := len(bodies)
		bodies = append(bodies, body)
		mu.Unlock()
		answer(w, body, n)
	}))
	t.Cleanup(service.Close)
	return service, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any{}, bodies...)
	}
}

// answerToolCall answers as a model that calls the check's tool, streamed
// in fragments when the request streams.
func answerToolCall(w http.ResponseWriter, body map[string]any) {
	if body["stream"] == true {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"midden_connection_check","arguments":""}}]}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"ok\""}}]}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":":true}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}`+"\n\ndata: [DONE]\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"midden_connection_check","arguments":"{\"ok\":true}"}}]},"finish_reason":"tool_calls"}]}`)
}

func refuseWith(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message, "type": "invalid_request_error"}})
}

func connectService(t *testing.T, app *App, service *httptest.Server, key string) {
	t.Helper()
	input := map[string]string{"providerKind": "custom_openai", "endpoint": service.URL + "/v1"}
	if key != "" {
		input["apiKey"] = key
	}
	if reply := callModels(t, app, "POST", "/api/models/instances", input); reply.code != 200 {
		t.Fatalf("create: %d %s", reply.code, reply.raw)
	}
}

func checkModelOf(t *testing.T, app *App, model string) modelReply {
	t.Helper()
	reply := callModels(t, app, "POST", "/api/models/instances/custom_openai/check", map[string]string{"model": model})
	if reply.code != 200 {
		t.Fatalf("check %s: %d %s", model, reply.code, reply.raw)
	}
	return reply
}

// changeKernelConfig changes config.json as the person or Compa might.
func changeKernelConfig(t *testing.T, app *App, change func(*kernelConfig)) {
	t.Helper()
	cfg := modelConfigOf(t, app)
	change(cfg)
	if err := saveKernelConfig(app.paths.Kernel, cfg); err != nil {
		t.Fatal(err)
	}
}

// Test tool calling sends what the kernel's turns send: a stream that asks
// for its usage, the agent's max_tokens and temperature, and the tool choice
// left to the model; a provider that refuses stream_options is asked again
// without them, as the kernel asks it.
func TestToolCheckAsksAsTheKernelAsks(t *testing.T) {
	service, bodies := recordingModelService(t, []string{"fixture", "gpt-5-mini"}, func(w http.ResponseWriter, body map[string]any, n int) {
		if _, asked := body["stream_options"]; asked && n == 0 {
			refuseWith(w, http.StatusBadRequest, "Unrecognized request argument supplied: stream_options")
			return
		}
		answerToolCall(w, body)
	})
	app := newTestApp(t)
	connectService(t, app, service, "")
	if reply := checkModelOf(t, app, "fixture"); reply.Status != "tested" {
		t.Fatalf("check = %s", reply.raw)
	}
	sent := bodies()
	if len(sent) != 2 {
		t.Fatalf("requests = %v, want the refused one and its retry", sent)
	}
	first, retry := sent[0], sent[1]
	options, _ := first["stream_options"].(map[string]any)
	tools, _ := first["tools"].([]any)
	if first["stream"] != true || options["include_usage"] != true || first["max_tokens"] != float64(kernelMaxTokens) ||
		first["temperature"] != kernelTemperature || first["tool_choice"] != "auto" || len(tools) != 1 || first["model"] != "fixture" {
		t.Fatalf("the check's request = %v", first)
	}
	if _, asked := retry["stream_options"]; asked || retry["stream"] != true {
		t.Fatalf("the retry = %v, want the stream without stream_options", retry)
	}

	// The agent's own limits, and the field a model takes them in, are the kernel's.
	changeKernelConfig(t, app, func(cfg *kernelConfig) {
		defaults := objectAt(cfg.agents, true, "defaults")
		defaults["max_tokens"], defaults["temperature"], defaults["context_window"] = 4096, 0.2, 6000
	})
	if reply := checkModelOf(t, app, "gpt-5-mini"); reply.Status != "tested" {
		t.Fatalf("check = %s", reply.raw)
	}
	sent = bodies()
	if body := sent[len(sent)-1]; body["max_completion_tokens"] != float64(4096) || body["max_tokens"] != nil || body["temperature"] != 0.2 {
		t.Fatalf("the check's request for a reasoning model = %v", body)
	}
	// An instance that turns streaming off is asked once, with its own field
	// for the limit and its extra body.
	changeKernelConfig(t, app, func(cfg *kernelConfig) {
		cfg.instance("custom_openai").Runtime = json.RawMessage(`{"streaming":false,"max_tokens_field":"max_output_tokens","extra_body":{"top_p":0.5}}`)
	})
	if reply := checkModelOf(t, app, "fixture"); reply.Status != "tested" {
		t.Fatalf("check = %s", reply.raw)
	}
	sent = bodies()
	if body := sent[len(sent)-1]; body["stream"] == true || body["stream_options"] != nil || body["max_output_tokens"] != float64(4096) ||
		body["top_p"] != 0.5 {
		t.Fatalf("the check's request without streaming = %v", body)
	}
}

// A failed check says why, in words a person can act on, with the
// provider's own reason; and a refusal says turns would fail the same way.
func TestToolCheckSaysWhyItFailed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		key    string
		answer func(http.ResponseWriter, map[string]any)
		words  []string
	}{
		{"a refused field", "", func(w http.ResponseWriter, _ map[string]any) {
			refuseWith(w, http.StatusBadRequest, "Unsupported parameter: 'max_tokens' is not supported with this model.")
		}, []string{"turns on this model fail the same way (HTTP 400)", "Unsupported parameter: 'max_tokens' is not supported with this model."}},
		{"a refused key", "synthetic-key-only", func(w http.ResponseWriter, _ map[string]any) {
			refuseWith(w, http.StatusUnauthorized, "Incorrect API key provided.")
		}, []string{"refused the key or sign-in (HTTP 401)", "Incorrect API key provided."}},
		{"a free tier that refuses", "", func(w http.ResponseWriter, _ map[string]any) {
			refuseWith(w, http.StatusForbidden, "Free tier exhausted.")
		}, []string{"refused access without a key (HTTP 403)", "free tier", "Free tier exhausted."}},
		{"an unknown model", "", func(w http.ResponseWriter, _ map[string]any) {
			refuseWith(w, http.StatusNotFound, "The model does not exist.")
		}, []string{"doesn't serve this model (HTTP 404)"}},
		{"a limit", "", func(w http.ResponseWriter, _ map[string]any) {
			refuseWith(w, http.StatusTooManyRequests, "Rate limit reached.")
		}, []string{"busy or over its limit", "try again later"}},
		{"no tool call", "", func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"I can't."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		}, []string{"answered without calling the tool"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, _ := recordingModelService(t, []string{"fixture"}, func(w http.ResponseWriter, body map[string]any, _ int) { tc.answer(w, body) })
			app := newTestApp(t)
			connectService(t, app, service, tc.key)
			reply := checkModelOf(t, app, "fixture")
			for _, words := range tc.words {
				if reply.Status != "failed" || !strings.Contains(reply.Message, words) {
					t.Fatalf("message = %q, want %q", reply.Message, words)
				}
			}
			if tc.key != "" && strings.Contains(reply.raw, tc.key) {
				t.Fatal("the message repeats the key")
			}
		})
	}
}

// An extension provider's check streams through the service, as the
// kernel's turns on it do, and a refusal comes back in the service's words.
func TestExtensionToolCheckStreamsThroughTheService(t *testing.T) {
	fake := newFakeExtensionService(t)
	app := extensionTestApp(t)
	connectFakeService(t, app, fake, nil)
	check := func() modelReply {
		reply := callModels(t, app, "POST", "/api/models/instances/ext-provider-b/check", map[string]string{"model": "provider-b-model-1"})
		if reply.code != 200 {
			t.Fatalf("check: %d %s", reply.code, reply.raw)
		}
		return reply
	}
	if reply := check(); reply.Status != "tested" {
		t.Fatalf("check = %s", reply.raw)
	}
	fake.mu.Lock()
	sent := fake.chats[len(fake.chats)-1]
	fake.mu.Unlock()
	if options, _ := sent["stream_options"].(map[string]any); sent["stream"] != true || options["include_usage"] != true ||
		sent["max_tokens"] != float64(kernelMaxTokens) || sent["temperature"] != kernelTemperature {
		t.Fatalf("the check's request through the service = %v", sent)
	}
	fake.mu.Lock()
	fake.refuse = "Unsupported parameter: max_tokens"
	fake.mu.Unlock()
	if reply := check(); reply.Status != "failed" || !strings.Contains(reply.Message, "turns on this model fail the same way") ||
		!strings.Contains(reply.Message, "Unsupported parameter: max_tokens") {
		t.Fatalf("a refused check through the service = %q", reply.Message)
	}
}
