package hostconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/harness"
)

func TestHostConfigurationKeepsNativeShapesAndOnlyExplicitBindings(t *testing.T) {
	for _, host := range []string{"claude", "copilot", "codex", "opencode"} {
		config, err := Build(host, `C:\Example Files\midden.exe`, map[string]string{"MIDDEN_CLAUDE_ROOT": `C:\Synthetic\claude`})
		if err != nil {
			t.Fatal(err)
		}
		if host == "codex" {
			if config.Format != "toml" || !strings.Contains(config.Text, `[mcp_servers.midden]`) || !strings.Contains(config.Text, `command = "C:\\Example Files\\midden.exe"`) {
				t.Fatalf("TOML: %s", config.Text)
			}
			continue
		}
		var value map[string]any
		if err := json.Unmarshal([]byte(config.Text), &value); err != nil {
			t.Fatal(err)
		}
		if host == "opencode" {
			server := value["mcp"].(map[string]any)["midden"].(map[string]any)
			if len(server["command"].([]any)) != 2 || server["type"] != "local" {
				t.Fatalf("OpenCode: %+v", server)
			}
		} else {
			server := value["mcpServers"].(map[string]any)["midden"].(map[string]any)
			if server["command"] != `C:\Example Files\midden.exe` || len(server["args"].([]any)) != 1 {
				t.Fatalf("stdio: %+v", server)
			}
		}
	}
	if _, err := Build("unknown", "midden", nil); err == nil {
		t.Fatal("unknown host accepted")
	}
	if _, err := Build("codex", "midden", map[string]string{"API_KEY": "must-not-copy"}); err == nil {
		t.Fatal("credential binding copied")
	}
}

func TestHostConfigurationIncludesOnlyActiveSafeCustomBindings(t *testing.T) {
	t.Cleanup(func() { _ = harness.ResetBuiltins() })
	dir := t.TempDir()
	gemini := `{"schema":"midden.harness-profile/v1","tool":"gemini","display_name":"Gemini CLI","driver":"jsonl-tree","discovery":{"default_root":"~/.gemini","env_var":"MIDDEN_GEMINI_ROOT","sessions_subdir":"chats","file_ext":".jsonl"}}`
	sqlite := `{"schema":"midden.harness-profile/v1","tool":"sqlite-custom","display_name":"Unsupported SQLite","driver":"sqlite-store","discovery":{"env_var":"MIDDEN_SQLITE_CUSTOM_DB"}}`
	credential := `{"schema":"midden.harness-profile/v1","tool":"cred-probe","display_name":"Credential Probe","driver":"jsonl-tree","discovery":{"env_var":"MIDDEN_API_KEY_FILE","sessions_subdir":"chats","file_ext":".jsonl"}}`
	for name, raw := range map[string]string{"gemini.json": gemini, "sqlite-custom.json": sqlite, "credential.json": credential} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := harness.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	config, err := Build("claude", "midden", map[string]string{
		"MIDDEN_HOME":         `C:\Synthetic\state`,
		"MIDDEN_HARNESS_DIR":  dir,
		"MIDDEN_GEMINI_ROOT":  `C:\Synthetic\gemini`,
		"MIDDEN_SOURCES_ONLY": "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(config.Text), &value); err != nil {
		t.Fatal(err)
	}
	env := value["mcpServers"].(map[string]any)["midden"].(map[string]any)["env"].(map[string]any)
	if env["MIDDEN_GEMINI_ROOT"] != `C:\Synthetic\gemini` || env["MIDDEN_HARNESS_DIR"] != dir {
		t.Fatalf("active custom bindings missing: %+v", env)
	}
	if env["MIDDEN_SOURCES_ONLY"] != "1" {
		t.Fatalf("strict scope marker missing: %+v", env)
	}
	for _, key := range []string{"MIDDEN_SQLITE_CUSTOM_DB", "MIDDEN_API_KEY_FILE", "MIDDEN_UNDECLARED_ROOT"} {
		value := "synthetic-value"
		if key == "MIDDEN_API_KEY_FILE" {
			value = "synthetic-secret"
		}
		if _, err := Build("claude", "midden", map[string]string{key: value}); err == nil {
			t.Fatalf("unsafe or undeclared binding was accepted: %s", key)
		}
	}
	if _, err := Build("claude", "midden", map[string]string{"MIDDEN_SOURCES_ONLY": "0"}); err == nil {
		t.Fatal("invalid strict scope marker was accepted")
	}
}
