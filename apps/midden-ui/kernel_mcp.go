package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// configureCoreMCP manages only Midden's own server entry, preserving other
// MCP servers and an explicit global opt-out. Core uses the same source
// roots/state and files cwd as calls from the App's deterministic screens.
func configureCoreMCP(cfg *kernelConfig, setup kernelSetup) error {
	if setup.Core == "" {
		return nil
	}
	if fi, err := os.Stat(setup.Core); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	tools, err := cfg.rawObject("tools")
	if err != nil {
		return err
	}
	mcp := map[string]json.RawMessage{}
	if raw, ok := tools["mcp"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &mcp); err != nil || mcp == nil {
			return fmt.Errorf("config.json tools.mcp must be an object")
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := mcp["servers"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("config.json tools.mcp.servers must be an object")
		}
	}
	args := []string{"mcp"}
	if setup.Skills != "" {
		args = append(args, "--skills", setup.Skills)
	}
	servers["midden-core"], _ = json.Marshal(map[string]any{"enabled": true, "deferred": false, "trusted": true, "type": "stdio",
		"command": setup.Core, "args": args, "cwd": filepath.Join(setup.Workspace, "files"), "env": setup.CoreEnv, "call_timeout_seconds": 120})
	mcp["servers"], _ = json.Marshal(servers)
	if _, chosen := mcp["enabled"]; !chosen {
		mcp["enabled"] = json.RawMessage("true")
	}
	tools["mcp"], _ = json.Marshal(mcp)
	return cfg.setRawObject("tools", tools)
}
