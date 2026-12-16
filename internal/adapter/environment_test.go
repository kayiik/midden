package adapter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExplicitEnvironmentRootsDoNotReadUnrelatedStores(t *testing.T) {
	t.Setenv("MIDDEN_CLAUDE_ROOT", t.TempDir())
	t.Setenv("MIDDEN_COPILOT_ROOT", "")
	t.Setenv("MIDDEN_OPENCODE_DB", "")
	t.Setenv("MIDDEN_CODEX_ROOT", "")
	adapters := All()
	if len(adapters) != 1 || adapters[0].Tool() != "claude" {
		t.Fatal("explicit source configuration widened into ambient stores")
	}
}

func TestCustomEnvironmentRootsIncludeOnlySafeDeclaredBindings(t *testing.T) {
	t.Cleanup(func() { _ = ResetHarnesses() })
	dir := t.TempDir()
	gemini := `{"schema":"midden.harness-profile/v1","tool":"gemini","display_name":"Gemini CLI","driver":"jsonl-tree","discovery":{"default_root":"~/.gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	sqlite := `{"schema":"midden.harness-profile/v1","tool":"sqlite-custom","display_name":"Unsupported SQLite","driver":"sqlite-store","discovery":{"env_var":"MIDDEN_SQLITE_CUSTOM_DB"}}`
	credential := `{"schema":"midden.harness-profile/v1","tool":"cred-probe","display_name":"Credential Probe","driver":"jsonl-tree","discovery":{"env_var":"MIDDEN_API_KEY_FILE","sessions_subdir":"chats","file_ext":".jsonl"}}`
	for name, raw := range map[string]string{"gemini.json": gemini, "sqlite-custom.json": sqlite, "credential.json": credential} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := LoadHarnessDir(dir); err != nil {
		t.Fatalf("LoadHarnessDir: %v", err)
	}
	geminiRoot := filepath.Join(t.TempDir(), "gemini")
	t.Setenv("MIDDEN_GEMINI_ROOT", geminiRoot)
	t.Setenv("MIDDEN_SQLITE_CUSTOM_DB", filepath.Join(t.TempDir(), "sqlite"))
	t.Setenv("MIDDEN_API_KEY_FILE", "synthetic-secret")

	roots := EnvironmentRoots()
	if !roots.Strict || roots.Extra["gemini"] != geminiRoot {
		t.Fatalf("safe custom root missing: %+v", roots)
	}
	if _, ok := roots.Extra["sqlite-custom"]; ok {
		t.Fatalf("unsupported custom root was copied: %+v", roots.Extra)
	}
	if _, ok := roots.Extra["cred-probe"]; ok {
		t.Fatalf("credential-shaped root was copied: %+v", roots.Extra)
	}

	t.Setenv(SourcesOnlyEnv, "1")
	t.Setenv("MIDDEN_GEMINI_ROOT", "")
	strict := EnvironmentRoots()
	if !strict.Strict {
		t.Fatal("sources-only marker did not create a strict scope")
	}
	if len(strict.Extra) != 0 {
		t.Fatalf("sources-only scope inherited custom roots: %+v", strict.Extra)
	}
}

func TestEffectiveSourceEnvironmentStrictEmptyClaudeOnlyAndCustomDefault(t *testing.T) {
	t.Cleanup(func() { _ = ResetHarnesses() })
	dir := t.TempDir()
	gemini := `{"schema":"midden.harness-profile/v1","tool":"gemini","display_name":"Gemini CLI","driver":"jsonl-tree","discovery":{"default_root":"sources/gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	if err := os.WriteFile(filepath.Join(dir, "gemini.json"), []byte(gemini), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadHarnessDir(dir); err != nil {
		t.Fatalf("LoadHarnessDir: %v", err)
	}

	empty := EffectiveSourceEnvironment(Roots{Strict: true})
	if !empty.Strict {
		t.Fatal("strict empty scope was not strict")
	}
	for _, key := range []string{"MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT", "MIDDEN_OPENCODE_DB", "MIDDEN_GEMINI_ROOT"} {
		if empty.Environment[key] != "" {
			t.Fatalf("strict empty scope leaked %s: %+v", key, empty.Environment)
		}
	}

	claudeOnly := EffectiveSourceEnvironment(Roots{Claude: filepath.Join(dir, "claude"), Strict: true})
	if claudeOnly.Environment["MIDDEN_CLAUDE_ROOT"] == "" {
		t.Fatalf("Claude-only scope lost Claude root: %+v", claudeOnly.Environment)
	}
	if claudeOnly.Environment["MIDDEN_GEMINI_ROOT"] != "" {
		t.Fatalf("Claude-only scope inherited Gemini default: %+v", claudeOnly.Environment)
	}

	def := EffectiveSourceEnvironment(Roots{})
	want := filepath.Join(dir, "sources", "gemini")
	if def.Strict || def.Environment["MIDDEN_GEMINI_ROOT"] != want {
		t.Fatalf("custom default root mismatch: %+v", def)
	}
}
