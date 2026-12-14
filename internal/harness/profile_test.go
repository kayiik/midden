package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/midden/internal/core"
)

func TestBuiltinProfilesLoadAndValidate(t *testing.T) {
	if err := ResetBuiltins(); err != nil {
		t.Fatalf("ResetBuiltins failed: %v", err)
	}
	for _, tool := range []core.Tool{core.ToolClaude, core.ToolCodex, core.ToolCopilot, core.ToolOpencode} {
		p := Get(tool)
		if p == nil {
			t.Fatalf("missing built-in harness profile for %q", tool)
		}
		if p.Schema != Schema || p.Source != "builtin" {
			t.Fatalf("unexpected profile metadata for %q: %+v", tool, p)
		}
		if p.TestedVersions[0] == "" || p.TestedVersions[1] == "" {
			t.Fatalf("missing tested_versions for %q", tool)
		}
	}
	if got, ok := ToolForIDPrefix("ses_abc123"); !ok || got != core.ToolOpencode {
		t.Fatalf("ToolForIDPrefix(ses_abc123) = (%q, %v), want (opencode, true)", got, ok)
	}
}

func TestLoadDirOverlaysAndFailsClosedOnInvalidProfile(t *testing.T) {
	t.Cleanup(func() { _ = ResetBuiltins() })

	dir := t.TempDir()
	override := `{
		"schema": "midden.harness-profile/v1",
		"tool": "claude",
		"display_name": "Claude Custom",
		"driver": "jsonl-tree",
		"tested_versions": ["3.0.0", "3.2.0"],
		"discovery": {"default_root": "~/.claude", "sessions_subdir": "transcripts", "file_ext": ".jsonl"},
		"assay_kinds": {"custom_signal": "signal"}
	}`
	if err := os.WriteFile(filepath.Join(dir, "claude.json"), []byte(override), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDir(dir); err != nil {
		t.Fatalf("LoadDir valid override failed: %v", err)
	}
	got := Get(core.ToolClaude)
	if got.Discovery.SessionsSubdir != "transcripts" || got.TestedVersions != [2]string{"3.0.0", "3.2.0"} {
		t.Fatalf("override not applied: %+v", got)
	}

	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "broken.json"), []byte(`{"schema":"wrong/v9","tool":"x","driver":"jsonl-tree"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDir(badDir); err == nil {
		t.Fatal("expected LoadDir to fail closed on invalid schema")
	}
}

func TestRelativeCustomDefaultRootIsAnchoredToProfile(t *testing.T) {
	t.Cleanup(func() { _ = ResetBuiltins() })
	dir := t.TempDir()
	raw := `{"schema":"midden.harness-profile/v1","tool":"gemini","driver":"jsonl-tree","discovery":{"default_root":"sources/gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	if err := os.WriteFile(filepath.Join(dir, "gemini.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDir(dir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	got := Get(core.Tool("gemini"))
	if got == nil {
		t.Fatal("gemini profile missing")
	}
	want := filepath.Join(dir, "sources", "gemini")
	if got.ResolveDefaultRoot() != want {
		t.Fatalf("relative default root = %q, want %q", got.ResolveDefaultRoot(), want)
	}
}
