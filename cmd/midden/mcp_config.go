package main

import (
	"fmt"
	"io"
	"os"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/hostconfig"
)

func runMCPConfig(args []string, out io.Writer) error {
	fs, service, asJSON := materialFlags("mcp-config")
	host := fs.String("host", "", "MCP host: claude, copilot, codex or opencode")
	defaultExecutable, err := os.Executable()
	if err != nil {
		return err
	}
	executable := fs.String("core", defaultExecutable, "Core executable to put in the host configuration")
	destination := fs.String("out", "", "new snippet file; merge into host settings yourself")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("mcp-config accepts --host, --core and optional --out")
	}
	env := map[string]string{"MIDDEN_HOME": service.State, "MIDDEN_CLAUDE_ROOT": "", "MIDDEN_COPILOT_ROOT": "", "MIDDEN_CODEX_ROOT": "", "MIDDEN_OPENCODE_DB": ""}
	// Resolve the same selected stores as this CLI. Some hosts pass only PATH
	// to MCP children, so ambient HOME must not change the source/state scope.
	// No provider credentials or arbitrary inherited variables enter snippets.
	for _, source := range adapter.AllWithRoots(service.Roots) {
		switch value := source.(type) {
		case *adapter.Claude:
			env["MIDDEN_CLAUDE_ROOT"] = value.Root
		case *adapter.Copilot:
			env["MIDDEN_COPILOT_ROOT"] = value.Root
		case *adapter.Codex:
			env["MIDDEN_CODEX_ROOT"] = value.Root
		case *adapter.Opencode:
			env["MIDDEN_OPENCODE_DB"] = value.DB
		}
	}
	config, err := hostconfig.Build(*host, *executable, env)
	if err != nil {
		return err
	}
	if *destination != "" {
		if err := service.CheckDestination(*destination); err != nil {
			return err
		}
		if err := writeCLIFile(*destination, []byte(config.Text)); err != nil {
			return err
		}
		return emitMaterial(out, *asJSON, map[string]any{"host": config.Host, "format": config.Format, "path": *destination, "notice": "New configuration fragment only. Merge with existing settings and start a new host session; no existing host file was changed."})
	}
	if *asJSON {
		return emitMaterial(out, true, config)
	}
	_, err = io.WriteString(out, config.Text)
	return err
}
