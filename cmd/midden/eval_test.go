package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/plugin"
)

func TestEvalRunZeroTestsIsNonZero(t *testing.T) {
	var out bytes.Buffer
	err := runEval([]string{"run", "--dir", t.TempDir(), "--json"}, &out)
	if err == nil {
		t.Fatal("zero-test eval run returned success")
	}
	var report map[string]any
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("eval JSON report invalid: %v", err)
	}
	if report["valid"] != false || report["tests"] != float64(0) {
		t.Fatalf("eval report was not explicit: %+v", report)
	}
}

func TestEvalAddAndRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "evals")
	candidate := plugin.NewExtractorCandidate("finding", "assistant", "Synthetic desired result.", []plugin.SourceRef{{
		Tool: core.ToolClaude, SessionID: "synthetic", RecordID: "1",
	}})
	fixture := map[string]any{
		"schema":     "midden.eval/v1",
		"name":       "cli-pass",
		"candidates": []plugin.ExtractorCandidate{candidate},
		"want":       []string{"desired result"},
		"reject":     []string{},
	}
	raw, _ := json.Marshal(fixture)
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runEval([]string{"add", "--dir", dir, "--name", "cli-pass", path}, &out); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runEval([]string{"run", "--dir", dir, "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report["valid"] != true || report["tests"] != float64(1) {
		t.Fatalf("CLI eval did not pass: %+v", report)
	}
}
