package main

// Test tool calling asks one model for one inert tool call, in a request
// shaped as the kernel shapes the requests of a turn. Compa's chat client
// streams the request and asks the stream for its usage, caps the answer at
// the agent's max_tokens, sends the agent's temperature and lets the tool
// choice to the model, and adds the instance's extra body fields last; when
// the provider refuses stream_options it asks again without them, and when it
// can't stream it answers once. A check that passes this way says the model
// takes the requests the assistant's turns send. Thinking levels and tool
// schema transforms aren't copied: the check sets no thinking level and its
// tool's schema is already simple.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"

	core "github.com/kayiik/llmgw-core"
	"github.com/kayiik/llmgw-core/providers"
	"github.com/kayiik/llmgw-core/translation"
)

const probeToolName = "midden_connection_check"

// The agent's defaults when config.json sets none, as Compa sets them.
const (
	kernelMaxTokens   = 32768
	kernelTemperature = 0.7
)

// requestShape is how the kernel shapes its requests to one model of one
// instance.
type requestShape struct {
	stream         bool
	maxTokensField string
	maxTokens      int
	temperature    float64
	extraBody      map[string]any
}

// openAIReasoningModel matches OpenAI's o-series reasoning models.
var openAIReasoningModel = regexp.MustCompile(`^o\d`)

// kernelRequestShape reads the shape from the agent's defaults and the
// instance's runtime settings, as the kernel does: it streams unless the
// instance turns streaming off, and always for an extension provider; it
// sends max_completion_tokens instead of max_tokens to OpenAI's reasoning
// models and GLM, unless the instance names the field; it keeps max_tokens
// below the context window; and it sends Kimi K2 a temperature of 1.
func kernelRequestShape(cfg *kernelConfig, instance *providerInstance, model string) (requestShape, error) {
	var runtime struct {
		Streaming      *bool          `json:"streaming"`
		MaxTokensField string         `json:"max_tokens_field"`
		ExtraBody      map[string]any `json:"extra_body"`
	}
	if len(instance.Runtime) > 0 {
		if err := decodeJSON(instance.Runtime, &runtime); err != nil {
			return requestShape{}, fmt.Errorf("provider instance %q has unreadable runtime settings", instance.ID)
		}
	}
	shape := requestShape{stream: runtime.Streaming == nil || *runtime.Streaming || instance.extensionProvider() != "",
		maxTokensField: strings.TrimSpace(runtime.MaxTokensField), maxTokens: kernelMaxTokens, temperature: kernelTemperature,
		extraBody: maps.Clone(runtime.ExtraBody)}
	if shape.extraBody == nil {
		shape.extraBody = map[string]any{}
	}
	defaults := objectAt(cfg.agents, false, "defaults")
	if n, ok := jsonNumber(defaults["max_tokens"]); ok && n >= 1 {
		shape.maxTokens = int(n)
	}
	window := shape.maxTokens * 4
	if n, ok := jsonNumber(defaults["context_window"]); ok && n >= 1 {
		window = int(n)
	}
	if shape.maxTokens >= window {
		shape.maxTokens = max(window/2, 1)
	}
	if t, ok := jsonNumber(defaults["temperature"]); ok {
		shape.temperature = t
	}
	lower := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(lower, "kimi") && strings.Contains(lower, "k2") {
		shape.temperature = 1.0
	}
	if shape.maxTokensField == "" {
		shape.maxTokensField = "max_tokens"
		if base := lower[strings.LastIndex(lower, "/")+1:]; openAIReasoningModel.MatchString(base) ||
			strings.Contains(lower, "gpt-5") || strings.Contains(lower, "glm") {
			shape.maxTokensField = "max_completion_tokens"
		}
	}
	kind := instance.extensionProvider()
	if kind == "" {
		kind = instance.ProviderKind
	}
	if strings.EqualFold(strings.TrimSpace(kind), "minimax") {
		if _, set := shape.extraBody["reasoning_split"]; !set {
			shape.extraBody["reasoning_split"] = true
		}
	}
	return shape, nil
}

// jsonNumber reads a number from a decoded JSON value.
func jsonNumber(raw any) (float64, bool) {
	switch value := raw.(type) {
	case json.Number:
		n, err := value.Float64()
		return n, err == nil
	case float64:
		return value, true
	case int:
		return float64(value), true
	}
	return 0, false
}

// probeBody is the check's request: the person's words and one inert tool,
// with the fields the kernel's requests carry.
func probeBody(model string, shape requestShape) map[string]any {
	body := map[string]any{
		"model": model,
		"messages": []any{map[string]any{"role": "user",
			"content": "This is a connection check with no user files. Call " + probeToolName + " with ok=true. Do not answer with prose."}},
		"tools": []any{map[string]any{"type": "function", "function": map[string]any{
			"name": probeToolName, "description": "An inert tool-capability probe. No command or file operation is executed.",
			"parameters": map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}},
				"required": []string{"ok"}, "additionalProperties": false}}}},
		"tool_choice":        "auto",
		shape.maxTokensField: shape.maxTokens,
		"temperature":        shape.temperature,
	}
	maps.Copy(body, shape.extraBody)
	return body
}

// probeToolCall asks model for the inert tool call as the kernel would ask;
// nothing is executed.
func probeToolCall(ctx context.Context, provider core.Provider, credential *core.Credential, model string, shape requestShape) error {
	body := probeBody(model, shape)
	if !shape.stream {
		return invokeProbe(ctx, provider, credential, model, body)
	}
	body["stream"] = true
	askedUsage := false
	if _, set := body["stream_options"]; !set {
		body["stream_options"] = map[string]any{"include_usage": true}
		askedUsage = true
	}
	err := streamProbe(ctx, provider, credential, model, body)
	if err != nil && askedUsage && ctx.Err() == nil && rejectsStreamOptions(err) {
		// As the kernel does: ask again without the field it refused.
		delete(body, "stream_options")
		err = streamProbe(ctx, provider, credential, model, body)
	}
	return err
}

// streamProbe sends the streamed request and reads the tool calls its chunks
// carry. A provider that serves Chat Completions without streaming them is
// asked once, without the stream, as the kernel asks it.
func streamProbe(ctx context.Context, provider core.Provider, credential *core.Credential, model string, body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	stream, err := provider.Stream(ctx, core.Request{Surface: core.ModelSurfaceChatCompletions, Model: model, Body: raw,
		ContentType: core.ContentTypeJSON, Credential: credential})
	if err != nil {
		if ctx.Err() == nil && replayable(provider, model, err) {
			once := maps.Clone(body)
			once["stream"] = false
			delete(once, "stream_options")
			return invokeProbe(ctx, provider, credential, model, once)
		}
		return err
	}
	defer stream.Close()
	var calls probeCalls
	for {
		frame, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(frame), "\n") {
			data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
			if data = strings.TrimSpace(data); !ok || data == "" || data == "[DONE]" {
				continue
			}
			var chunk struct {
				Choices []struct {
					Index int `json:"index"`
					Delta struct {
						ToolCalls []probeCallDelta `json:"tool_calls"`
					} `json:"delta"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				return fmt.Errorf("the provider's stream carried something other than chat completion chunks: %w", err)
			}
			if chunk.Error != nil {
				return fmt.Errorf("the provider's stream ended with an error: %s", chunk.Error.Message)
			}
			for _, choice := range chunk.Choices {
				for _, delta := range choice.Delta.ToolCalls {
					calls.add(choice.Index, delta)
				}
			}
		}
	}
	return calls.check()
}

// invokeProbe sends the request without a stream and reads the tool calls of
// its answer.
func invokeProbe(ctx context.Context, provider core.Provider, credential *core.Credential, model string, body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	response, err := provider.Invoke(ctx, core.Request{Surface: core.ModelSurfaceChatCompletions, Model: model, Body: raw,
		ContentType: core.ContentTypeJSON, Credential: credential})
	if err != nil {
		return err
	}
	var answer struct {
		Choices []struct {
			Message struct {
				ToolCalls []probeCallDelta `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(response.Body, &answer); err != nil {
		return fmt.Errorf("the provider answered with something other than a chat completion: %w", err)
	}
	var calls probeCalls
	for index, choice := range answer.Choices {
		for _, call := range choice.Message.ToolCalls {
			calls.add(index, call)
		}
	}
	return calls.check()
}

// replayable reports a stream the provider refused to open that one answer
// without a stream stands in for, as the kernel's transport decides: the
// provider can't stream, or it serves Chat Completions but not their stream.
func replayable(provider core.Provider, model string, err error) bool {
	var surfaceErr *core.SurfaceError
	if !errors.As(err, &surfaceErr) {
		var providerErr *core.ProviderError
		return errors.As(err, &providerErr) && providerErr.Class == core.ProviderErrorUnsupported
	}
	native := provider.NativeSurfaces(model)
	return translation.ServesChat(native...) && !translation.ServesStream(core.ModelSurfaceChatCompletions, native...)
}

// rejectsStreamOptions reports the refusal of a request for naming
// stream_options: a 400 or 422 whose error mentions it, as the kernel reads
// it.
func rejectsStreamOptions(err error) bool {
	status := core.ClassifyError(err).StatusCode
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		if text := strings.ToLower(e.Error()); strings.Contains(text, "stream_options") || strings.Contains(text, "include_usage") {
			return true
		}
	}
	return false
}

// probeCallDelta is a tool call, or a part of one, in a chunk or an answer.
type probeCallDelta struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type probeCall struct {
	name      string
	arguments strings.Builder
}

func (c *probeCall) complete() bool {
	arguments := strings.TrimSpace(c.arguments.String())
	return arguments != "" && json.Valid([]byte(arguments))
}

// probeCalls assembles tool calls from their parts the way Compa's chat
// client does: by choice and index, the name replaced rather than repeated,
// and the arguments joined from string fragments, or given whole.
type probeCalls struct {
	calls []*probeCall
	byKey map[[2]int]*probeCall
}

func (a *probeCalls) add(choice int, delta probeCallDelta) {
	index := len(a.calls)
	if delta.Index != nil {
		index = *delta.Index
	}
	if a.byKey == nil {
		a.byKey = map[[2]int]*probeCall{}
	}
	call := a.byKey[[2]int{choice, index}]
	if call == nil {
		call = &probeCall{}
		a.calls = append(a.calls, call)
		a.byKey[[2]int{choice, index}] = call
	}
	if name := strings.TrimSpace(delta.Function.Name); name != "" {
		call.name = name
	}
	raw := strings.TrimSpace(string(delta.Function.Arguments))
	switch {
	case raw == "" || raw == "null":
	case raw[0] != '"':
		call.arguments.Reset()
		call.arguments.WriteString(raw)
	default:
		var fragment string
		if json.Unmarshal([]byte(raw), &fragment) == nil && fragment != "" {
			if call.complete() && strings.HasPrefix(strings.TrimSpace(fragment), "{") {
				call.arguments.Reset()
			}
			call.arguments.WriteString(fragment)
		}
	}
}

// check passes when the model called the probe tool with ok=true.
func (a *probeCalls) check() error {
	for _, call := range a.calls {
		if call.name != probeToolName {
			continue
		}
		var arguments map[string]any
		if err := json.Unmarshal([]byte(call.arguments.String()), &arguments); err != nil {
			return fmt.Errorf("the model called the tool with arguments that aren't JSON, so the assistant couldn't use its calls: %w", err)
		}
		if arguments["ok"] == true {
			return nil
		}
	}
	return errNoToolCall
}

// errNoToolCall is a model that answered without the tool call.
var errNoToolCall = errors.New("the model answered without calling the tool, so the assistant can't use it: " +
	"it doesn't take tools, or they aren't turned on for it at the provider")

// probeFailure says why a check failed, in words a person can act on, with
// the provider's own reason where it gave one: a field of the assistant's
// requests it refuses, a key or sign-in it refuses, or, for a connection
// without one, access it refuses, a model it doesn't know, its limits, or no
// answer in time.
func probeFailure(err error, timeout string, keyless bool) string {
	if errors.Is(err, errNoToolCall) || errors.Is(err, errSignInRequired) {
		return err.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "the provider didn't answer within " + timeout + "; try again, or check that it runs"
	}
	reason := providerReason(err)
	switch status := core.ClassifyError(err).StatusCode; {
	case (status == http.StatusUnauthorized || status == http.StatusForbidden) && keyless:
		return fmt.Sprintf("the provider refused access without a key (HTTP %d); a free tier may be used up for now, or closed to this model: %s", status, reason)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Sprintf("the provider refused the key or sign-in (HTTP %d): %s", status, reason)
	case status == http.StatusNotFound:
		return fmt.Sprintf("the provider doesn't serve this model (HTTP 404): %s", reason)
	case status == http.StatusPaymentRequired:
		return "the provider wants payment for this model (HTTP 402): " + reason
	case status == http.StatusTooManyRequests:
		return "the provider is busy or over its limit for now (HTTP 429); try again later: " + reason
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return fmt.Sprintf("the provider refused the request the assistant's turns send, so turns on this model fail the same way (HTTP %d): %s", status, reason)
	case status >= 500:
		return fmt.Sprintf("the provider failed (HTTP %d); try again later: %s", status, reason)
	}
	return reason
}

// listFailure says why a provider's model list didn't load, with the
// provider's own reason.
func listFailure(err error) string {
	if errors.Is(err, errSignInRequired) {
		return err.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "the provider didn't answer in time; check that it runs and the address is right"
	}
	reason := providerReason(err)
	switch status := core.ClassifyError(err).StatusCode; {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Sprintf("the provider refused the key or sign-in (HTTP %d): %s", status, reason)
	case status == http.StatusNotFound:
		return "nothing answers with a model list at this address (HTTP 404); check the address: " + reason
	case status == http.StatusTooManyRequests:
		return "the provider is busy or over its limit for now (HTTP 429); try again later: " + reason
	case status >= 500:
		return fmt.Sprintf("the provider failed (HTTP %d); try again later: %s", status, reason)
	}
	return reason
}

// providerReason is the provider's own words for a failure: the diagnostic
// llmgw-core keeps of the upstream's answer, without its label, or else the
// error itself.
func providerReason(err error) string {
	var invocation *providers.InvocationError
	if errors.As(err, &invocation) && strings.TrimSpace(invocation.Msg) != "" {
		if _, words, found := strings.Cut(invocation.Msg, "upstream returned "); found {
			if _, rest, cut := strings.Cut(words, ": "); cut && strings.TrimSpace(rest) != "" {
				return strings.TrimSpace(rest)
			}
		}
		return invocation.Msg
	}
	return err.Error()
}
