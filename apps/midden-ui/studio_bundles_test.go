package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestValidateCoreArgsAllowsStudioBundlesAndConfinesPaths(t *testing.T) {
	files := t.TempDir()
	skills := t.TempDir()
	if err := os.MkdirAll(filepath.Join(files, "sources", "demo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "intent.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	app := &App{
		opts:  Options{Skills: skills},
		paths: appPaths{Files: files},
	}

	valid := [][]string{
		{"context", "pack", "--json", "--collection", "sources/demo", "--budget", "4000", "--privacy", "private", "--out", "pack.json"},
		{"skill", "bundle", "--json", "--collection", "sources/demo", "--name", "midden-skill-builder", "--skills", skills, "--out", "skill-out"},
		{"flow", "bundle", "--json", "intent.json", "--collection", "sources/demo", "--out", "flow-out"},
		{"corpus", "export", "--json", "--collection", "sources/demo", "--privacy", "private", "--seed", "42", "--out", "corpus-out"},
		{"usage", "outcome", "--json", "--name", "demo", "--days", "7"},
	}
	for _, args := range valid {
		if err := app.validateCoreArgs(args); err != nil {
			t.Fatalf("expected valid studio core args %v to pass, got: %v", args, err)
		}
	}

	// Negative controls: arbitrary --skills dir, path escape on flow intent, unsupported sub-operation.
	invalid := [][]string{
		{"skill", "bundle", "--json", "--collection", "sources/demo", "--name", "x", "--skills", t.TempDir(), "--out", "bad-skill"},
		{"flow", "bundle", "--json", "../outside.json", "--collection", "sources/demo", "--out", "bad-flow"},
		{"context", "delete", "--json"},
	}
	for _, args := range invalid {
		if err := app.validateCoreArgs(args); err == nil {
			t.Fatalf("expected invalid studio core args %v to fail", args)
		}
	}
}

func TestCoreSkillBundlePassesNameAndInstalledSkillsToCore(t *testing.T) {
	files := t.TempDir()
	bundlesDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bundlesDir, "skill-builder"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundlesDir, "skill-builder", "SKILL.md"), []byte("# Skill\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := &App{opts: Options{Skills: bundlesDir}, paths: appPaths{Files: files}}
	req := httptest.NewRequest(http.MethodPost, "/api/core/skill/bundle",
		bytes.NewBufferString(`{"collection":"sources/demo","skill":"midden-skill-builder","out":"skill-out"}`))
	rec := httptest.NewRecorder()
	coreReq, err := app.coreSkillBundle(rec, req, "")
	if err != nil {
		t.Fatalf("coreSkillBundle: %v", err)
	}
	if !slices.Contains(coreReq.args, "midden-skill-builder") {
		t.Fatalf("expected the unchanged skill name in core args, got %v", coreReq.args)
	}
	if !slices.Contains(coreReq.args, bundlesDir) {
		t.Fatalf("expected the explicit installed skills root in core args, got %v", coreReq.args)
	}
}
