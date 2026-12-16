package media

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
)

func mediaFixture(t *testing.T) (string, Manifest) {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "store")
	transcript := filepath.Join(store, "projects", "fixture", "media-session.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"user","cwd":"/synthetic/media","version":"2.1.272","message":{"content":"The synthetic correction was recorded."}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	service := material.Service{State: filepath.Join(root, "state"), Roots: adapter.Roots{Claude: store, Strict: true}}
	view, err := service.Open(material.Source{Tool: core.ToolClaude, ID: "media-session"}, material.ReadOptions{Limit: 10, Chars: 800})
	if err != nil || len(view.Records) != 1 {
		t.Fatalf("source fixture: %+v, %v", view, err)
	}
	if _, err := service.Collect(material.CollectOptions{Views: []string{view.ID}, Out: filepath.Join(root, "sources")}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"slide.mp4", "narration.wav"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("synthetic asset, not a real renderer fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := Manifest{Schema: VideoSchema, Sources: "sources", Audio: "narration.wav", Slides: []Slide{{ID: "opening", Video: "slide.mp4", Out: 0.6, Script: "The source reports a correction.", Notes: "Synthetic example.", Records: []string{view.Records[0].ID}}}}
	return root, m
}

func writeManifest(t *testing.T, root string, m Manifest) string {
	t.Helper()
	path := filepath.Join(root, "video.json")
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMediaPlanBindsEvidenceAndCreatesTheInspectedRequest(t *testing.T) {
	root, m := mediaFixture(t)
	plan, err := Load(writeManifest(t, root, m))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Duration != 0.6 || plan.SourcesDigest == "" {
		t.Fatalf("missing evidence/timing: %+v", plan)
	}
	request := plan.Request(root, filepath.Join(root, "new.mp4"))
	edit := request["edit_decisions"].(map[string]any)
	if edit["render_runtime"] != "ffmpeg" || request["timeout_seconds"] != 110 || request["audio_path"] != filepath.Join(root, "narration.wav") {
		t.Fatalf("contract drift: %+v", request)
	}
	cut := edit["cuts"].([]map[string]any)[0]
	if cut["source"] != filepath.Join(root, "slide.mp4") || cut["out_seconds"] != 0.6 {
		t.Fatalf("cut drift: %+v", cut)
	}
}

func TestMediaPlanRejectsMissingEvidenceBadTimingAndPathEscapes(t *testing.T) {
	for _, kind := range []string{"record", "timing", "outside", "remote", "schema", "still-image", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			root, m := mediaFixture(t)
			switch kind {
			case "record":
				m.Slides[0].Records = []string{"invented"}
			case "timing":
				m.Slides[0].Out = -1
			case "outside":
				m.Audio = "../outside.wav"
			case "remote":
				m.Audio = "https://example.invalid/narration.wav"
			case "schema":
				m.Schema = "unknown/v1"
			case "still-image":
				m.Slides[0].Video = "slide.png"
			case "duplicate":
				m.Slides = append(m.Slides, m.Slides[0])
			}
			if _, err := Load(writeManifest(t, root, m)); err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
	root, m := mediaFixture(t)
	path := writeManifest(t, root, m)
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, []byte(` {"extra":true}`)...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}
