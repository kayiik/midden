package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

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
	ambientExtra := service.Roots.Extra
	service.Roots.Extra = nil // keep the roots named on this command distinct until scope is known
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("mcp-config accepts --host, --core and optional --out")
	}
	strictRequested := false
	explicitRoots := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "sources-only" {
			strictRequested = service.Roots.Strict
		}
		explicitRoots[f.Name] = true
	})
	if strictRequested {
		if !explicitRoots["claude-root"] {
			service.Roots.Claude = ""
		}
		if !explicitRoots["copilot-root"] {
			service.Roots.Copilot = ""
		}
		if !explicitRoots["codex-root"] {
			service.Roots.Codex = ""
		}
		if !explicitRoots["opencode-db"] {
			service.Roots.Opencode = ""
		}
	} else if service.Roots.Extra == nil {
		service.Roots.Extra = ambientExtra
	} else {
		for tool, root := range ambientExtra {
			if _, selected := service.Roots.Extra[tool]; !selected {
				service.Roots.Extra[tool] = root
			}
		}
	}
	state, err := adapter.ResolveExplicitRoot(service.State)
	if err != nil || state == "" {
		return fmt.Errorf("invalid Midden state directory")
	}
	service.State = state
	sourceEnvironment := adapter.EffectiveSourceEnvironment(service.Roots)
	env := map[string]string{"MIDDEN_HOME": state}
	for key, value := range sourceEnvironment.Environment {
		env[key] = value
	}
	if sourceEnvironment.Strict {
		env[adapter.SourcesOnlyEnv] = "1"
	}
	// Resolve the same selected stores as this CLI. Some hosts pass only PATH
	// to MCP children, so ambient HOME must not change the source/state scope.
	// No provider credentials or arbitrary inherited variables enter snippets.
	if dir := strings.TrimSpace(os.Getenv("MIDDEN_HARNESS_DIR")); dir != "" {
		if resolved, err := adapter.ResolveExplicitRoot(dir); err == nil {
			env["MIDDEN_HARNESS_DIR"] = resolved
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
