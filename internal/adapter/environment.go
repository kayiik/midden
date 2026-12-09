package adapter

import (
	"os"
	"strings"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/harness"
)

// Explicit source environment configuration is a closed set of declared
// harness environment variables. It never changes an AI CLI's own home,
// authentication or conversation storage.
func EnvironmentRoots() Roots {
	roots := Roots{
		Copilot:  strings.TrimSpace(os.Getenv("MIDDEN_COPILOT_ROOT")),
		Claude:   strings.TrimSpace(os.Getenv("MIDDEN_CLAUDE_ROOT")),
		Opencode: strings.TrimSpace(os.Getenv("MIDDEN_OPENCODE_DB")),
		Codex:    strings.TrimSpace(os.Getenv("MIDDEN_CODEX_ROOT")),
	}
	for _, p := range harness.All() {
		tool := core.Tool(p.Tool)
		if tool == core.ToolCopilot || tool == core.ToolClaude || tool == core.ToolOpencode || tool == core.ToolCodex {
			continue
		}
		if p.Discovery.EnvVar != "" {
			if val := strings.TrimSpace(os.Getenv(p.Discovery.EnvVar)); val != "" {
				if roots.Extra == nil {
					roots.Extra = map[string]string{}
				}
				roots.Extra[p.Tool] = val
			}
		}
	}
	roots.Strict = roots.Copilot != "" || roots.Claude != "" || roots.Opencode != "" || roots.Codex != "" || len(roots.Extra) > 0
	return roots
}
