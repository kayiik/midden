package adapter

import (
	"os"
	"strings"
)

// Explicit source environment configuration is a closed set. It never changes
// an AI CLI's own home, authentication or conversation storage.
func EnvironmentRoots() Roots {
	roots := Roots{
		Copilot:  strings.TrimSpace(os.Getenv("MIDDEN_COPILOT_ROOT")),
		Claude:   strings.TrimSpace(os.Getenv("MIDDEN_CLAUDE_ROOT")),
		Opencode: strings.TrimSpace(os.Getenv("MIDDEN_OPENCODE_DB")),
		Codex:    strings.TrimSpace(os.Getenv("MIDDEN_CODEX_ROOT")),
	}
	roots.Strict = roots.Copilot != "" || roots.Claude != "" || roots.Opencode != "" || roots.Codex != ""
	return roots
}
