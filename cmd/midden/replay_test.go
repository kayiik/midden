package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/replay"
)

func replayFixture(t *testing.T) (material.Service, material.View, string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "projects", "fixture", "replay-session.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	text := `{"type":"user","cwd":"/synthetic/replay","version":"2.1.272","timestamp":"2026-10-16T00:00:00Z","message":{"content":"Show the recorded work, not execute it."}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-16T00:00:01Z","message":{"content":[{"type":"tool_use","id":"call-one","name":"bash","input":{"command":"echo RECORDED_ONLY"}}]}}` + "\n" +
		`{"type":"user","timestamp":"2026-10-16T00:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"call-one","content":"RECORDED_ONLY"}]}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-16T00:00:03Z","message":{"content":"The command was reported in the source."}}` + "\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	service := material.Service{State: t.TempDir(), Roots: adapter.Roots{Claude: root, Strict: true}}
	view, err := service.Open(material.Source{Tool: core.ToolClaude, ID: "replay-session"}, material.ReadOptions{Limit: 20, Chars: 800, IncludeTools: true})
	if err != nil {
		t.Fatal(err)
	}
	collection := filepath.Join(t.TempDir(), "sources")
	if _, err := service.Collect(material.CollectOptions{Views: []string{view.ID}, Out: collection}); err != nil {
		t.Fatal(err)
	}
	return service, view, collection, path
}

func TestReplayCLIExportsVerifiedCollectionAndMetadataWithoutChangingSources(t *testing.T) {
	_, view, collection, transcript := replayFixture(t)
	before, _ := os.ReadFile(transcript)
	path := filepath.Join(t.TempDir(), "demo.cast")
	var output bytes.Buffer
	args := []string{"--collection", collection, "--out", path, "--sources-only", "--json"}
	if err := runReplay(args, &output); err != nil {
		t.Fatal(err)
	}
	var result replay.Report
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Records != len(view.Records) || result.Partial || result.Metadata != path+".replay.json" {
		t.Fatalf("result: %s", output.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("echo RECORDED_ONLY")) || !bytes.Contains(data, []byte("[TOOL")) {
		t.Fatalf("missing recorded tools: %s", data)
	}
	raw, err := os.ReadFile(result.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	var metadata replay.Report
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	if len(metadata.RecordIDs) != len(view.Records) || metadata.CollectionDigest == "" || len(metadata.SourceDigests) != 1 {
		t.Fatalf("incomplete references: %s", raw)
	}
	if err := runReplay(args, &output); err == nil {
		t.Fatal("existing output accepted")
	}
	if now, _ := os.ReadFile(path); !bytes.Equal(data, now) {
		t.Fatal("existing replay changed")
	}
	if now, _ := os.ReadFile(transcript); !bytes.Equal(before, now) {
		t.Fatal("source changed")
	}
	if report, err := material.Verify(collection); err != nil || !report.Valid {
		t.Fatalf("evidence changed: %+v, %v", report, err)
	}
}

func TestReplayCLISelectionAndReadOnlyBoundaries(t *testing.T) {
	service, view, collection, _ := replayFixture(t)
	out := filepath.Join(t.TempDir(), "selected.cast")
	var output bytes.Buffer
	if err := runReplay([]string{"--view", view.ID, "--state", service.State, "--record", view.Records[0].ID, "--out", out, "--sources-only", "--json"}, &output); err != nil {
		t.Fatal(err)
	}
	var report replay.Report
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || !report.Partial || report.Records != 1 {
		t.Fatalf("selection: %s, %v", output.String(), err)
	}
	for name, args := range map[string][]string{
		"unknown record":     {"--collection", collection, "--record", "absent"},
		"conflicting inputs": {"--collection", collection, "--view", view.ID},
		"protected store":    {"--collection", collection, "--codex-root", service.Roots.Claude},
	} {
		path := filepath.Join(t.TempDir(), "not-created", "new.cast")
		if name == "protected store" {
			path = filepath.Join(service.Roots.Claude, "not-created", "new.cast")
		}
		args = append(args, "--sources-only", "--out", path)
		if err := runReplay(args, &output); err == nil {
			t.Fatalf("accepted %s", name)
		}
		if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
			t.Fatalf("%s created a parent directory", name)
		}
	}
	inside := filepath.Join(collection, "new.cast")
	if err := runReplay([]string{"--collection", collection, "--out", inside, "--sources-only"}, &output); err == nil {
		t.Fatal("wrote inside evidence pack")
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Fatal("evidence pack modified")
	}
}

func TestReplayCLITamperedEvidenceAndUnavailableRendererKeepOutputsAbsent(t *testing.T) {
	_, _, collection, _ := replayFixture(t)
	root := t.TempDir()
	t.Setenv("PATH", root)
	path := filepath.Join(root, "missing", "new.mp4")
	var output bytes.Buffer
	if err := runReplay([]string{"--collection", collection, "--out", path, "--sources-only"}, &output); err == nil || !strings.Contains(err.Error(), "FFmpeg") {
		t.Fatalf("renderer failure: %v", err)
	}
	for _, name := range []string{path, path + ".replay.json"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("left a false artifact: %s", name)
		}
	}
	file, err := os.OpenFile(filepath.Join(collection, "records.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("\n")
	file.Close()
	path = filepath.Join(root, "tampered.cast")
	if err := runReplay([]string{"--collection", collection, "--out", path, "--sources-only"}, &output); err == nil {
		t.Fatal("accepted tampered pack")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote replay from tampered evidence")
	}
}
