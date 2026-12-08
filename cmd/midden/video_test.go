package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/media"
)

func TestMediaVideoPlanCLIKeepsSourcesAndRefusesProtectedOutputs(t *testing.T) {
	_, view, collection, _ := replayFixture(t)
	root := filepath.Dir(collection)
	for _, name := range []string{"slide.mp4", "narration.wav"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("placeholder for plan, not rendering evidence"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := media.Manifest{Schema: media.VideoSchema, Sources: "sources", Audio: "narration.wav", Slides: []media.Slide{{ID: "opening", Video: "slide.mp4", Out: 1, Script: "The source reports an outcome.", Records: []string{view.Records[0].ID}}}}
	raw, _ := json.Marshal(manifest)
	input := filepath.Join(root, "video.json")
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	request := filepath.Join(root, "request.json")
	args := []string{"plan", input, "--out", request, "--video-out", filepath.Join(root, "new.mp4"), "--sources-only", "--json"}
	var output bytes.Buffer
	if err := runVideo(args, &output); err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || report["action"] != "plan" {
		t.Fatalf("plan: %s, %v", output.String(), err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.mp4")); !os.IsNotExist(err) {
		t.Fatal("plan pretended to render a video")
	}
	if err := runVideo(args, &output); err == nil {
		t.Fatal("overwrote a request")
	}
	if verified, err := material.Verify(collection); err != nil || !verified.Valid {
		t.Fatalf("modified sources: %+v, %v", verified, err)
	}
	protected := filepath.Join(collection, "not-created", "request.json")
	if err := runVideo([]string{"plan", input, "--out", protected, "--video-out", filepath.Join(root, "unused.mp4"), "--sources-only"}, &output); err == nil {
		t.Fatal("wrote into evidence pack")
	}
	if _, err := os.Stat(filepath.Dir(protected)); !os.IsNotExist(err) {
		t.Fatal("created protected parent")
	}
}
