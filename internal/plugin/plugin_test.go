package plugin

import (
	"testing"

	"github.com/kayiik/midden/internal/core"
)

type testProvider struct{}

func (testProvider) New(map[string]string) core.Adapter {
	return nil
}

type testSource struct {
	tool core.Tool
}

func (p testSource) Tool() core.Tool {
	return p.tool
}

func (p testSource) Capabilities() []Capability {
	return []Capability{ReadSessions, ReadEvidence}
}

func (p testSource) Provider() ProviderFactory {
	return testProvider{}
}

func TestSourcePluginRegistrationAndExtractorContract(t *testing.T) {
	source := testSource{tool: core.Tool("fourth")}
	if err := Register(source); err != nil {
		t.Fatal(err)
	}
	defer Unregister(source.Tool())

	found := Find(source.Tool())
	if found == nil || !HasCapability(found, ReadEvidence) {
		t.Fatal("registered source capabilities were not available")
	}
	candidate := NewExtractorCandidate(
		"finding",
		"assistant",
		"A synthetic finding.",
		[]SourceRef{{Tool: source.Tool(), SessionID: "session", RecordID: "3"}},
	)
	if err := ValidateExtractorCandidate(candidate); err != nil {
		t.Fatal(err)
	}
	candidate.SourceRefs = nil
	if err := ValidateExtractorCandidate(candidate); err == nil {
		t.Fatal("extractor candidate without source refs passed validation")
	}
}
