// Package hostconfig renders MCP setup fragments without changing a host's
// existing configuration or credentials.
package hostconfig

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/kayiik/midden/internal/harness"
)

type Configuration struct {
	Host   string `json:"host"`
	Format string `json:"format"`
	Text   string `json:"text"`
}

func Build(host, executable string, environment map[string]string) (Configuration, error) {
	result := Configuration{Host: host, Format: "json"}
	if executable == "" || len(executable) > 2048 || strings.ContainsAny(executable, "\x00\r\n") {
		return result, fmt.Errorf("Core executable must be a bounded local command/path")
	}
	env := map[string]string{}
	allowed := map[string]bool{
		"MIDDEN_HOME":         true,
		"MIDDEN_HARNESS_DIR":  true,
		"MIDDEN_SOURCES_ONLY": true,
		"MIDDEN_CLAUDE_ROOT":  true,
		"MIDDEN_COPILOT_ROOT": true,
		"MIDDEN_CODEX_ROOT":   true,
		"MIDDEN_OPENCODE_DB":  true,
	}
	for _, key := range harness.ActiveSafeDiscoveryEnvNames() {
		allowed[key] = true
	}
	for key, value := range environment {
		if !allowed[key] || len(value) > 2048 || strings.ContainsAny(value, "\x00\r\n") {
			return result, fmt.Errorf("unsupported host environment binding")
		}
		if key == "MIDDEN_SOURCES_ONLY" && value != "1" {
			return result, fmt.Errorf("unsupported host environment scope marker")
		}
		env[key] = value
	}
	var config map[string]any
	switch host {
	case "claude":
		config = map[string]any{"mcpServers": map[string]any{"midden": map[string]any{"type": "stdio", "command": executable, "args": []string{"mcp"}, "env": env}}}
	case "copilot":
		config = map[string]any{"mcpServers": map[string]any{"midden": map[string]any{"type": "local", "command": executable, "args": []string{"mcp"}, "env": env, "tools": []string{"*"}}}}
	case "opencode":
		config = map[string]any{"$schema": "https://opencode.ai/config.json", "mcp": map[string]any{"midden": map[string]any{"type": "local", "command": []string{executable, "mcp"}, "enabled": true, "environment": env, "timeout": 15000}}}
	case "codex":
		result.Format = "toml"
		quote := func(value string) string { raw, _ := json.Marshal(value); return string(raw) }
		var text strings.Builder
		fmt.Fprintf(&text, "[mcp_servers.midden]\ncommand = %s\nargs = [\"mcp\"]\nstartup_timeout_sec = 15\ntool_timeout_sec = 120\n", quote(executable))
		if len(env) > 0 {
			text.WriteString("\n[mcp_servers.midden.env]\n")
			keys := []string{}
			for key := range env {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				fmt.Fprintf(&text, "%s = %s\n", key, quote(env[key]))
			}
		}
		result.Text = text.String()
		return result, nil
	default:
		return result, fmt.Errorf("host must be claude, copilot, codex or opencode")
	}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return result, err
	}
	result.Text = string(raw) + "\n"
	return result, nil
}
