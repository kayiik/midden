package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func fixtureWAV() []byte {
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, uint32(36+1600))
	out.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(8000), uint32(16000), uint16(2), uint16(16)} {
		binary.Write(&out, binary.LittleEndian, v)
	}
	out.WriteString("data")
	binary.Write(&out, binary.LittleEndian, uint32(1600))
	out.Write(make([]byte, 1600))
	return out.Bytes()
}

func TestStudioMediaUsesDeclaredSurfacesAndExistingCredentialTransport(t *testing.T) {
	wav := fixtureWAV()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-media-key" {
			t.Error("stored media credential did not reach provider")
		}
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer r.MultipartForm.RemoveAll()
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			data, _ := io.ReadAll(file)
			file.Close()
			if r.FormValue("model") != "stt" || !bytes.Equal(data, wav) {
				t.Error("transcription body changed")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"text":"A synthetic spoken request."}`)
		case "/v1/audio/speech":
			var input map[string]any
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			if input["model"] != "tts" || input["input"] != "Read the reported outcome." || input["voice"] != "alloy" {
				t.Errorf("speech request: %v", input)
			}
			w.Header().Set("Content-Type", "audio/wav")
			w.Write(wav)
		default:
			t.Errorf("unexpected media operation %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	app := newTestApp(t)
	storeTestModel(t, app, server.URL+"/v1", "synthetic-media-key")
	instance := fixtureInstance(server.URL + "/v1")
	if err := saveInstanceCatalog(app.paths.Kernel, instance, []catalogModel{
		{ID: "stt", Surfaces: []string{"audio_transcriptions"}},
		{ID: "tts", Surfaces: []string{"audio_speech"}},
		{ID: "image-reader", Surfaces: []string{"chat_completions"}, InputModalities: []string{"image", "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	capabilities := expectCore(t, app, "GET", "/api/capabilities", nil, 200)
	models := list(t, capabilities, "models")
	if len(models) != 3 || calls.Load() != 0 {
		t.Fatalf("declarations caused a probe or omitted models: %v", capabilities)
	}
	raw, _ := json.Marshal(capabilities)
	if bytes.Contains(raw, []byte("synthetic-media-key")) || bytes.Contains(raw, []byte(`"images"`)) {
		t.Fatalf("secret leaked or image input became generation: %s", raw)
	}
	request := httptest.NewRequest("POST", "http://127.0.0.1:18890/api/media/transcribe?target="+url.QueryEscape("fixture/stt"), bytes.NewReader(wav))
	request.Header.Set("X-Midden-CSRF", app.csrf)
	request.Header.Set("Content-Type", "audio/wav")
	response := httptest.NewRecorder()
	app.ServeHTTP(response, keyed(app, request))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"sent":false`) || !strings.Contains(response.Body.String(), "synthetic spoken") {
		t.Fatalf("transcribe: %d %s", response.Code, response.Body.String())
	}
	speech := callCore(t, app, "POST", "/api/media/speech", map[string]any{"target": "fixture/tts", "text": "Read the reported outcome.", "voice": "alloy"})
	if speech.status != 200 || speech.header.Get("Content-Type") != "audio/wav" || !bytes.Equal(speech.body, wav) {
		t.Fatalf("speech response: %d %s", speech.status, speech.body)
	}
	before := calls.Load()
	refused := callCore(t, app, "POST", "/api/media/speech", map[string]any{"target": "fixture/image-reader", "text": "No guessed generation."})
	if refused.status != 502 || calls.Load() != before {
		t.Fatalf("undeclared surface was invoked: %d %s", refused.status, refused.body)
	}
}

func TestStudioMediaAbsenceDoesNotWriteConfigurationOrCallProviders(t *testing.T) {
	app := newTestApp(t)
	result := expectCore(t, app, "GET", "/api/capabilities", nil, 200)
	if len(list(t, result, "models")) != 0 {
		t.Fatal("invented media capability")
	}
	reply := callCore(t, app, "POST", "/api/media/speech", map[string]any{"target": "missing/voice", "text": "A request."})
	if reply.status != 502 {
		t.Fatalf("missing capability: %d %s", reply.status, reply.body)
	}
}
