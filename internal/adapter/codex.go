package adapter

import (
	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
	"github.com/kayiik/midden/internal/harness"
)

// Codex reads OpenAI Codex CLI sessions via the declarative codex harness
// profile (internal/harness/profiles/codex.json, overridable via
// MIDDEN_HARNESS_DIR).
type Codex struct {
	Root string
}

func NewCodex() *Codex {
	p := harness.Get(core.ToolCodex)
	return &Codex{Root: p.ResolveDefaultRoot()}
}

func (c *Codex) driver() *JSONLAdapter {
	return NewJSONLAdapter(harness.Get(core.ToolCodex), c.Root)
}

func (c *Codex) Tool() core.Tool                              { return core.ToolCodex }
func (c *Codex) Available() bool                              { return c.driver().Available() }
func (c *Codex) Footprint() int64                             { return c.driver().Footprint() }
func (c *Codex) Sessions(sc core.Scope) ([]core.Session, error) { return c.driver().Sessions(sc) }
func (c *Codex) ResumeCmd(s core.Session, instruction string) string {
	return c.driver().ResumeCmd(s, instruction)
}
func (c *Codex) Harvest(s core.Session, maxTurns int) (core.Harvest, error) {
	return c.driver().Harvest(s, maxTurns)
}
func (c *Codex) Assay(s core.Session, maxCandidates int) (*assay.Manifest, error) {
	return c.driver().Assay(s, maxCandidates)
}
func (c *Codex) ReadEvidence(s core.Session, selection assay.Selection) (*assay.Manifest, error) {
	return c.driver().ReadEvidence(s, selection)
}
func (c *Codex) Usage(sessionID string) (cost.Usage, error) { return c.driver().Usage(sessionID) }
func (c *Codex) UsageEvents(s core.Session) ([]cost.Event, error) {
	return c.driver().UsageEvents(s)
}
func (c *Codex) ReadAssets(s core.Session, boundary assay.SourceView, digest string, records []int64) (AssetRead, error) {
	return c.driver().ReadAssets(s, boundary, digest, records)
}
