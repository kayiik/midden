package hostconfig

import (
	"encoding/json"
	"strings"
	"testing"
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
