package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	core "github.com/kayiik/llmgw-core"
)

type capabilityModel struct {
	Target   string   `json:"target"`
	Label    string   `json:"label"`
	Surfaces []string `json:"surfaces"`
	Ready    bool     `json:"ready"`
	Basis    string   `json:"basis"`
}

// mediaCapabilities reads declarations, never guesses capability from a model
// name or sends a probe. Chat audio is not a transcription/speech endpoint.
func (a *App) mediaCapabilities() ([]capabilityModel, error) {
	cfg, err := a.loadModelConfig()
	if err != nil {
		return nil, err
	}
	catalogs, err := loadCatalogs(a.paths.Kernel)
	if err != nil {
		return nil, err
	}
	roster := rosterByID()
	result := []capabilityModel{}
	for _, instance := range cfg.Instances {
		entry := catalogs[instance.ID]
		if !validCatalog(instance.ID, entry, instance) {
			continue
		}
		item, known := roster[instance.ProviderKind]
		ready := instance.State == instanceEnabled && a.credentialReady(instance, item, known)
		for _, model := range entry.Models {
			target := instance.ID + "/" + model.ID
			if _, err := parseExactTarget(target); err != nil {
				continue
			}
			label := model.DisplayName
			if label == "" {
				label = model.ID
			}
			result = append(result, capabilityModel{Target: target, Label: label, Surfaces: append([]string{}, model.Surfaces...), Ready: ready, Basis: "stored service catalog declaration; generation not probed"})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Target < result[j].Target })
	return result, nil
}

var mediaSlots = make(chan struct{}, 3)

func (a *App) invokeMedia(ctx context.Context, target string, surface core.ModelSurface, body []byte, contentType string) (core.Response, error) {
	var empty core.Response
	select {
	case mediaSlots <- struct{}{}:
		defer func() { <-mediaSlots }()
	case <-ctx.Done():
		return empty, ctx.Err()
	}
	parsed, err := parseExactTarget(target)
	if err != nil {
		return empty, err
	}
	cfg, err := a.loadModelConfig()
	if err != nil {
		return empty, err
	}
	instance := cfg.instance(parsed.Instance)
	if instance == nil || instance.State != instanceEnabled {
		return empty, fmt.Errorf("selected media connection is unavailable or disabled")
	}
	catalogs, err := loadCatalogs(a.paths.Kernel)
	if err != nil {
		return empty, err
	}
	entry := catalogs[instance.ID]
	declared := false
	if validCatalog(instance.ID, entry, instance) {
		for _, model := range entry.Models {
			if model.ID == parsed.Model && slices.Contains(model.Surfaces, string(surface)) {
				declared = true
			}
		}
	}
	if !declared {
		return empty, fmt.Errorf("selected model has not declared the %s capability; refresh its catalog or choose another service", surface)
	}
	secret, err := a.instanceSecret(instance)
	if err != nil {
		return empty, fmt.Errorf("selected media credential is unavailable")
	}
	provider, err := newCoreProvider(a.paths.Kernel, instance)
	if err != nil {
		return empty, err
	}
	credential, err := instanceCredential(ctx, a.paths.Kernel, instance, secret)
	if err != nil {
		return empty, fmt.Errorf("selected media sign-in is unavailable")
	}
	response, err := provider.Invoke(ctx, core.Request{Surface: surface, Model: parsed.Model, Body: body, ContentType: contentType, Credential: credential})
	if err != nil {
		return empty, fmt.Errorf("media service: %s", clip(a.withoutSecrets(redact(providerReason(err), secret)), 1000))
	}
	if len(response.Body) > 16<<20 {
		return empty, fmt.Errorf("media service response exceeds 16 MiB")
	}
	return response, nil
}

func (a *App) serveMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/api/media/transcribe":
		q, err := coreQuery(r, "target")
		if err != nil {
			apiError(w, 400, err.Error())
			return
		}
		target, err := parseExactTarget(q.Get("target"))
		if err != nil {
			apiError(w, 400, "select a declared transcription model")
			return
		}
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		ext := map[string]string{"audio/webm": "webm", "audio/wav": "wav", "audio/ogg": "ogg", "audio/mpeg": "mp3", "audio/mp4": "m4a"}[kind]
		if err != nil || ext == "" {
			apiError(w, 400, "record or upload WAV, WebM, Ogg, MP3 or M4A audio")
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil || len(raw) == 0 {
			apiError(w, 400, "recording must contain 1 byte to 8 MiB")
			return
		}
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("model", target.Model); err != nil {
			apiError(w, 500, "could not encode transcription request")
			return
		}
		part, err := form.CreateFormFile("file", "recording."+ext)
		if err != nil {
			apiError(w, 500, "could not encode recording")
			return
		}
		if _, err := part.Write(raw); err != nil {
			apiError(w, 500, "could not encode recording")
			return
		}
		form.Close()
		response, err := a.invokeMedia(ctx, target.String(), core.ModelSurfaceAudioTranscriptions, body.Bytes(), form.FormDataContentType())
		if err != nil {
			apiError(w, http.StatusBadGateway, err.Error())
			return
		}
		var result struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(response.Body, &result) != nil || len(result.Text) > 64000 {
			apiError(w, 502, "transcription service returned invalid or oversized text")
			return
		}
		respond(w, map[string]any{"text": result.Text, "target": target.String(), "empty": strings.TrimSpace(result.Text) == "", "sent": false})
	case "/api/media/speech":
		var input struct{ Target, Text, Voice string }
		if !decode(w, r, &input) {
			return
		}
		target, err := parseExactTarget(input.Target)
		if err != nil || strings.TrimSpace(input.Text) == "" || len(input.Text) > 8000 || len(input.Voice) > 100 {
			apiError(w, 400, "select a declared speech model and 1..8000 bytes to read")
			return
		}
		body := map[string]any{"model": target.Model, "input": input.Text, "response_format": "mp3"}
		if input.Voice != "" {
			body["voice"] = input.Voice
		}
		raw, _ := json.Marshal(body)
		response, err := a.invokeMedia(ctx, target.String(), core.ModelSurfaceAudioSpeech, raw, core.ContentTypeJSON)
		if err != nil {
			apiError(w, http.StatusBadGateway, err.Error())
			return
		}
		kind, _, err := mime.ParseMediaType(response.ContentType)
		if err != nil || !strings.HasPrefix(kind, "audio/") || len(response.Body) == 0 {
			apiError(w, 502, "speech service did not return audio")
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", "inline")
		w.Write(response.Body)
	default:
		apiError(w, 404, "media operation not found")
	}
}
