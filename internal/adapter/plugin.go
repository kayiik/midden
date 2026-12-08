package adapter

import (
	"github.com/kayiik/midden/internal/core"
	middenplugin "github.com/kayiik/midden/internal/plugin"
)

type builtinProvider struct {
	tool core.Tool
}

func (p builtinProvider) New(config map[string]string) core.Adapter {
	strict := config["strict"] == "true"
	_ = strict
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

func init() {
	for _, tool := range []core.Tool{
		core.ToolCopilot,
		core.ToolClaude,
		core.ToolOpencode,
		core.ToolCodex,
	} {
		_ = middenplugin.Register(builtinPlugin{tool: tool})
	}
}
