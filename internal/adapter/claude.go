package adapter

import (
	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
	"github.com/kayiik/midden/internal/harness"
)

// Claude reads Claude Code sessions via the declarative claude harness profile
// (internal/harness/profiles/claude.json, overridable via MIDDEN_HARNESS_DIR).
type Claude struct {
	Root string
}

func NewClaude() *Claude {
	p := harness.Get(core.ToolClaude)
	return &Claude{Root: p.ResolveDefaultRoot()}
}

func (c *Claude) driver() *JSONLAdapter {
	return NewJSONLAdapter(harness.Get(core.ToolClaude), c.Root)
}

func (c *Claude) Tool() core.Tool                              { return core.ToolClaude }
func (c *Claude) Available() bool                              { return c.driver().Available() }
func (c *Claude) Footprint() int64                             { return c.driver().Footprint() }
func (c *Claude) Sessions(sc core.Scope) ([]core.Session, error) { return c.driver().Sessions(sc) }
func (c *Claude) ResumeCmd(s core.Session, instruction string) string {
	return c.driver().ResumeCmd(s, instruction)
}
func (c *Claude) Harvest(s core.Session, maxTurns int) (core.Harvest, error) {
	return c.driver().Harvest(s, maxTurns)
}
func (c *Claude) Assay(s core.Session, maxCandidates int) (*assay.Manifest, error) {
	return c.driver().Assay(s, maxCandidates)
}
func (c *Claude) ReadEvidence(s core.Session, selection assay.Selection) (*assay.Manifest, error) {
	return c.driver().ReadEvidence(s, selection)
}
func (c *Claude) Usage(sessionID string) (cost.Usage, error) { return c.driver().Usage(sessionID) }
func (c *Claude) UsageEvents(s core.Session) ([]cost.Event, error) {
	return c.driver().UsageEvents(s)
}
func (c *Claude) ReadAssets(s core.Session, boundary assay.SourceView, digest string, records []int64) (AssetRead, error) {
	return c.driver().ReadAssets(s, boundary, digest, records)
}
func (c *Claude) liveMap() map[string]*core.Live { return c.driver().liveMap() }
