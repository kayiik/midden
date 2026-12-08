// Package plugin defines the source and extractor contracts used outside
// Midden's built-in adapters.
package plugin

import (
	"fmt"
	"sync"

	"github.com/kayiik/midden/internal/core"
)

type Capability string

const (
	ReadSessions Capability = "read_sessions"
	ReadEvidence Capability = "read_evidence"
	ReadAssets   Capability = "read_assets"
	ReadUsage    Capability = "read_usage"
	Resume       Capability = "resume"
)

// ProviderFactory creates a core Adapter from plugin-neutral configuration.
type ProviderFactory interface {
	New(map[string]string) core.Adapter
}

// SourcePlugin declares a source and the capabilities it provides.
type SourcePlugin interface {
	Tool() core.Tool
	Capabilities() []Capability
	Provider() ProviderFactory
}

var (
	registryMu sync.RWMutex
	registry   = map[core.Tool]SourcePlugin{}
)

// Register exposes a source plugin without changing core's source switch.
func Register(source SourcePlugin) error {
	if source == nil || source.Tool() == "" {
		return fmt.Errorf("source plugin is missing a tool")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	tool := source.Tool()
	if _, ok := registry[tool]; ok {
		return fmt.Errorf("source plugin %q is already registered", tool)
	}
	registry[tool] = source
	core.RegisterTool(tool)
	return nil
}

// Unregister removes a plugin. It is primarily used by isolated tests.
func Unregister(tool core.Tool) {
	registryMu.Lock()
	delete(registry, tool)
	registryMu.Unlock()
	core.UnregisterTool(tool)
}

// All returns every registered source plugin in stable tool order.
func All() []SourcePlugin {
	registryMu.RLock()
	defer registryMu.RUnlock()
	byTool := make(map[core.Tool]SourcePlugin, len(registry))
	for tool, source := range registry {
		byTool[tool] = source
	}
	out := make([]SourcePlugin, 0, len(byTool))
	for _, tool := range core.Tools {
		if source, ok := byTool[tool]; ok {
			out = append(out, source)
		}
	}
	for tool, source := range byTool {
		seen := false
		for _, listed := range out {
			if listed.Tool() == tool {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, source)
		}
	}
	return out
}

// Find resolves one registered source plugin.
func Find(tool core.Tool) SourcePlugin {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return registry[tool]
}

func HasCapability(source SourcePlugin, wanted Capability) bool {
	if source == nil {
		return false
	}
	for _, capability := range source.Capabilities() {
		if capability == wanted {
			return true
		}
	}
	return false
}
