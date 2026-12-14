package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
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

func TestMCPConfigIncludesOnlyActiveSafeCustomBindings(t *testing.T) {
	t.Cleanup(func() { _ = adapter.ResetHarnesses() })
	dir := t.TempDir()
	// An explicit root from the test runner would suppress profile defaults.
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB"} {
		t.Setenv(key, "")
	}
	t.Setenv(adapter.SourcesOnlyEnv, "")
	if err := os.Unsetenv(adapter.SourcesOnlyEnv); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	gemini := `{"schema":"midden.harness-profile/v1","tool":"gemini","display_name":"Gemini CLI","driver":"jsonl-tree","discovery":{"default_root":"sources/gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	sqlite := `{"schema":"midden.harness-profile/v1","tool":"sqlite-custom","display_name":"Unsupported SQLite","driver":"sqlite-store","discovery":{"env_var":"MIDDEN_SQLITE_CUSTOM_DB"}}`
	credential := `{"schema":"midden.harness-profile/v1","tool":"cred-probe","display_name":"Credential Probe","driver":"jsonl-tree","discovery":{"env_var":"MIDDEN_API_KEY_FILE","sessions_subdir":"chats","file_ext":".jsonl"}}`
	for name, raw := range map[string]string{"gemini.json": gemini, "sqlite-custom.json": sqlite, "credential.json": credential} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := adapter.LoadHarnessDir(dir); err != nil {
		t.Fatalf("LoadHarnessDir: %v", err)
	}
	geminiRoot := filepath.Join(t.TempDir(), "gemini")
	t.Setenv("MIDDEN_HARNESS_DIR", dir)
	t.Setenv("MIDDEN_GEMINI_ROOT", geminiRoot)
	t.Setenv("MIDDEN_SQLITE_CUSTOM_DB", filepath.Join(t.TempDir(), "sqlite"))
	t.Setenv("MIDDEN_API_KEY_FILE", "synthetic-secret")

	path := filepath.Join(t.TempDir(), "midden.json")
	var output bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--core", "midden", "--out", path}, &output); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCPServers map[string]struct {
			Environment map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	env := config.MCPServers["midden"].Environment
	if env["MIDDEN_HARNESS_DIR"] != dir || env["MIDDEN_GEMINI_ROOT"] != geminiRoot {
		t.Fatalf("active custom bindings missing: %+v", env)
	}
	for _, key := range []string{"MIDDEN_SQLITE_CUSTOM_DB", "MIDDEN_API_KEY_FILE"} {
		if _, ok := env[key]; ok {
			t.Fatalf("unsafe binding was copied: %s", key)
		}
	}

	t.Setenv("MIDDEN_GEMINI_ROOT", "")
	defaultPath := filepath.Join(t.TempDir(), "midden-default.json")
	var defaultOutput bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--core", "midden", "--out", defaultPath}, &defaultOutput); err != nil {
		t.Fatal(err)
	}
	defaultRaw, err := os.ReadFile(defaultPath)
	if err != nil {
		t.Fatal(err)
	}
	var defaultConfig struct {
		MCPServers map[string]struct {
			Environment map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(defaultRaw, &defaultConfig); err != nil {
		t.Fatal(err)
	}
	defaultEnv := defaultConfig.MCPServers["midden"].Environment
	expectedDefault := filepath.Join(dir, "sources", "gemini")
	if defaultEnv["MIDDEN_GEMINI_ROOT"] != expectedDefault {
		t.Fatalf("custom default_root was not anchored absolutely: %+v", defaultEnv)
	}

	strictPath := filepath.Join(t.TempDir(), "midden-strict.json")
	var strictOutput bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--core", "midden", "--sources-only", "--out", strictPath}, &strictOutput); err != nil {
		t.Fatal(err)
	}
	strictRaw, err := os.ReadFile(strictPath)
	if err != nil {
		t.Fatal(err)
	}
	var strictConfig struct {
		MCPServers map[string]struct {
			Environment map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(strictRaw, &strictConfig); err != nil {
		t.Fatal(err)
	}
	strictEnv := strictConfig.MCPServers["midden"].Environment
	if strictEnv["MIDDEN_SOURCES_ONLY"] != "1" {
		t.Fatalf("strict scope marker missing: %+v", strictEnv)
	}
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB", "MIDDEN_GEMINI_ROOT"} {
		if strictEnv[key] != "" {
			t.Fatalf("excluded source %s inherited a root: %+v", key, strictEnv)
		}
	}

	claudeStore := filepath.Join(t.TempDir(), "claude")
	claudePath := filepath.Join(t.TempDir(), "midden-claude-only.json")
	var claudeOutput bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--core", "midden", "--sources-only", "--claude-root", claudeStore, "--out", claudePath}, &claudeOutput); err != nil {
		t.Fatal(err)
	}
	claudeRaw, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	var claudeConfig struct {
		MCPServers map[string]struct {
			Environment map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(claudeRaw, &claudeConfig); err != nil {
		t.Fatal(err)
	}
	claudeEnv := claudeConfig.MCPServers["midden"].Environment
	if claudeEnv["MIDDEN_CLAUDE_ROOT"] != claudeStore {
		t.Fatalf("Claude-only scope lost Claude root: %+v", claudeEnv)
	}
	if claudeEnv["MIDDEN_GEMINI_ROOT"] != "" {
		t.Fatalf("Claude-only scope inherited Gemini default: %+v", claudeEnv)
	}

	t.Setenv("MIDDEN_GEMINI_ROOT", "")
	directRoot := filepath.Join(t.TempDir(), "gemini-direct")
	directPath := filepath.Join(t.TempDir(), "midden-direct.json")
	var directOutput bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--core", "midden", "--sources-only", "--source-root", "gemini=" + directRoot, "--out", directPath}, &directOutput); err != nil {
		t.Fatal(err)
	}
	directRaw, err := os.ReadFile(directPath)
	if err != nil {
		t.Fatal(err)
	}
	var directConfig struct {
		MCPServers map[string]struct {
			Environment map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(directRaw, &directConfig); err != nil {
		t.Fatal(err)
	}
	directEnv := directConfig.MCPServers["midden"].Environment
	if directEnv["MIDDEN_GEMINI_ROOT"] != directRoot || directEnv["MIDDEN_HARNESS_DIR"] != dir {
		t.Fatalf("caller-provided strict custom binding missing: %+v", directEnv)
	}
	other := strings.NewReplacer("gemini", "other", "MIDDEN_GEMINI_ROOT", "MIDDEN_OTHER_ROOT").Replace(gemini)
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	if err := adapter.LoadHarnessDir(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MIDDEN_OTHER_ROOT", t.TempDir())
	var selected bytes.Buffer
	if err := runMCPConfig([]string{"--host", "claude", "--sources-only", "--source-root", "gemini=" + directRoot}, &selected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(selected.Bytes(), &directConfig); err != nil {
		t.Fatal(err)
	}
	if env := directConfig.MCPServers["midden"].Environment; env["MIDDEN_OTHER_ROOT"] != "" || env["MIDDEN_GEMINI_ROOT"] != directRoot {
		t.Fatal("strict custom selection included another ambient source or lost its requested root")
	}

	for _, args := range [][]string{
		{"--host", "claude", "--extra-root", "gemini=" + directRoot},
		{"--host", "claude", "--gemini-root", directRoot},
	} {
		var output bytes.Buffer
		if err := runMCPConfig(args, &output); err == nil {
			t.Fatalf("redundant custom source alias was accepted: %v", args)
		}
	}
}
