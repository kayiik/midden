package adapter

import (
	"sync"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/harness"
	middenplugin "github.com/kayiik/midden/internal/plugin"
)

type builtinProvider struct {
	tool core.Tool
}

func (p builtinProvider) New(config map[string]string) core.Adapter {
	switch p.tool {
	case core.ToolCopilot:
		a := NewCopilot()
		if config["copilot"] != "" {
			a.Root = config["copilot"]
		}
		return a
	case core.ToolClaude:
		a := NewClaude()
		if config["claude"] != "" {
			a.Root = config["claude"]
		}
		return a
	case core.ToolOpencode:
		a := NewOpencode()
		if config["opencode"] != "" {
			a.DB = config["opencode"]
		}
		return a
	case core.ToolCodex:
		a := NewCodex()
		if config["codex"] != "" {
			a.Root = config["codex"]
		}
		return a
	default:
		if prof := harness.Get(p.tool); prof != nil && prof.Driver == harness.DriverJSONLTree {
			return NewJSONLAdapter(prof, config[string(p.tool)])
		}
		return nil
	}
}

type builtinPlugin struct {
	tool core.Tool
}

func (p builtinPlugin) Tool() core.Tool {
	return p.tool
}

func (p builtinPlugin) Capabilities() []middenplugin.Capability {
	return []middenplugin.Capability{
		middenplugin.ReadSessions,
		middenplugin.ReadEvidence,
		middenplugin.ReadAssets,
		middenplugin.ReadUsage,
		middenplugin.Resume,
	}
}

func (p builtinPlugin) Provider() middenplugin.ProviderFactory {
	return builtinProvider{tool: p.tool}
}

var (
	customProfileMu      sync.Mutex
	customProfilePlugins = map[core.Tool]bool{}
)

// SyncHarnessPlugins registers any user-configured jsonl-tree harness profiles
// as full SourcePlugins so they participate automatically in Collect, Harvest,
// Assay, Usage, and material views with zero Go code changes.
func SyncHarnessPlugins() {
	customProfileMu.Lock()
	defer customProfileMu.Unlock()
	for _, p := range harness.All() {
		tool := core.Tool(p.Tool)
		if p.Driver != harness.DriverJSONLTree {
			continue
		}
		if middenplugin.Find(tool) == nil {
			if err := middenplugin.Register(builtinPlugin{tool: tool}); err == nil {
				customProfilePlugins[tool] = true
			}
		}
	}
}

// LoadHarnessDir loads user-supplied *.json harness profiles from dir,
// updating existing harness mappings and registering any new jsonl-tree tools.
func LoadHarnessDir(dir string) error {
	if err := harness.LoadDir(dir); err != nil {
		return err
	}
	SyncHarnessPlugins()
	return nil
}

// ResetHarnesses restores embedded default harness profiles and unregisters
// any dynamically registered custom profile plugins.
func ResetHarnesses() error {
	customProfileMu.Lock()
	for tool := range customProfilePlugins {
		middenplugin.Unregister(tool)
		delete(customProfilePlugins, tool)
	}
	customProfileMu.Unlock()
	return harness.ResetBuiltins()
}

func init() {
	for _, tool := range []core.Tool{
		core.ToolCopilot,
		core.ToolClaude,
		core.ToolOpencode,
		core.ToolCodex,
	} {
		_ = middenplugin.Register(builtinPlugin{tool: tool})
	}
	SyncHarnessPlugins()
}
