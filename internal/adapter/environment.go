package adapter

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/harness"
)

const SourcesOnlyEnv = "MIDDEN_SOURCES_ONLY"

type SourceEnvironment struct {
	Strict      bool              `json:"strict"`
	Environment map[string]string `json:"environment"`
}

// ResolveExplicitRoot validates and anchors an explicit source root. Relative
// roots are resolved against the process working directory and returned as
// absolute paths so host PATH-only child environments cannot change scope.
func ResolveExplicitRoot(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return "", os.ErrInvalid
	}
	if strings.HasPrefix(value, "~/") || strings.HasPrefix(value, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		parts := strings.Split(strings.ReplaceAll(value[2:], `\`, "/"), "/")
		value = filepath.Join(append([]string{home}, parts...)...)
	}
	absolute, err := filepath.Abs(filepath.FromSlash(value))
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

// Explicit source environment configuration is a closed set of declared
// harness environment variables. It never changes an AI CLI's own home,
// authentication or conversation storage.
func EnvironmentRoots() Roots {
	var roots Roots
	marker, markerSet := os.LookupEnv(SourcesOnlyEnv)
	if markerSet && marker != "1" {
		return Roots{Strict: true}
	}
	roots.Strict = markerSet
	read := func(name string) string {
		raw := strings.TrimSpace(os.Getenv(name))
		if raw != "" {
			roots.Strict = true // an invalid explicit root is not permission to use HOME
		}
		root, _ := ResolveExplicitRoot(raw)
		return root
	}
	roots.Copilot, roots.Claude = read("MIDDEN_COPILOT_ROOT"), read("MIDDEN_CLAUDE_ROOT")
	roots.Opencode, roots.Codex = read("MIDDEN_OPENCODE_DB"), read("MIDDEN_CODEX_ROOT")
	for _, p := range harness.All() {
		name := p.Discovery.EnvVar
		if !harness.IsActiveCustomJSONLTool(core.Tool(p.Tool)) || !harness.IsSafeDiscoveryEnvName(name) {
			continue
		}
		if path := read(name); path != "" {
			if roots.Extra == nil {
				roots.Extra = map[string]string{}
			}
			roots.Extra[p.Tool] = path
		}
	}
	return roots
}

func EffectiveSourceEnvironment(roots Roots) SourceEnvironment {
	environment := map[string]string{
		"MIDDEN_CLAUDE_ROOT":  "",
		"MIDDEN_COPILOT_ROOT": "",
		"MIDDEN_CODEX_ROOT":   "",
		"MIDDEN_OPENCODE_DB":  "",
	}

	for _, name := range harness.ActiveSafeDiscoveryEnvNames() {
		environment[name] = ""
	}
	// Export the readers' actual locations, including host-specific defaults.
	for _, source := range AllWithRoots(roots) {
		var key, path string
		switch v := source.(type) {
		case *Claude:
			key, path = "MIDDEN_CLAUDE_ROOT", v.Root
		case *Codex:
			key, path = "MIDDEN_CODEX_ROOT", v.Root
		case *Copilot:
			key, path = "MIDDEN_COPILOT_ROOT", v.Root
		case *Opencode:
			key, path = "MIDDEN_OPENCODE_DB", v.DB
		case *JSONLAdapter:
			if !harness.IsSafeDiscoveryEnvName(v.Profile.Discovery.EnvVar) {
				continue
			}
			key, path = v.Profile.Discovery.EnvVar, v.Root
		}
		if _, declared := environment[key]; declared {
			environment[key], _ = ResolveExplicitRoot(path)
		}
	}

	return SourceEnvironment{Strict: roots.Strict, Environment: environment}
}
