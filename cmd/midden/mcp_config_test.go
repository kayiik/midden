package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPConfigSavesNewFragmentsAndKeepsSourceStoresUntouched(t *testing.T) {
	fixture := newContractFixture(t, false)
	path := filepath.Join(fixture.work, "opencode.json")
	var output bytes.Buffer
	args := []string{"--host", "opencode", "--core", "midden", "--out", path, "--json"}
	if err := runMCPConfig(args, &output); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCP map[string]struct{ Environment map[string]string }
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	env := config.MCP["midden"].Environment
	if env["MIDDEN_CLAUDE_ROOT"] != filepath.Join(fixture.home, "claude") || env["MIDDEN_HOME"] != filepath.Join(fixture.home, "state") || env["MIDDEN_CODEX_ROOT"] != "" {
		t.Fatalf("scope changed: %s", raw)
	}
	if err := runMCPConfig(args, &output); err == nil {
		t.Fatal("overwrote host fragment")
	}
	protected := filepath.Join(fixture.home, "claude", "not-created", "config.json")
	if err := runMCPConfig([]string{"--host", "claude", "--out", protected}, &output); err == nil {
		t.Fatal("wrote into a source store")
	}
	if _, err := os.Stat(filepath.Dir(protected)); !os.IsNotExist(err) {
		t.Fatal("created protected parent")
	}
}
