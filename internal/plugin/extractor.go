package plugin

import (
	"fmt"
	"strings"

	"github.com/kayiik/midden/internal/core"
)

const ExtractorCandidateSchema = "midden.extractor-candidate/v1"

type SourceRef struct {
	Tool         core.Tool `json:"tool"`
	SessionID    string    `json:"session_id"`
	RecordID     string    `json:"record_id"`
	SourceDigest string    `json:"source_digest,omitempty"`
}

type ExtractorCandidate struct {
	Schema     string      `json:"schema"`
	Kind       string      `json:"kind"`
	Role       string      `json:"role,omitempty"`
	Text       string      `json:"text"`
	SourceRefs []SourceRef `json:"source_refs"`
}

func NewExtractorCandidate(kind, role, text string, refs []SourceRef) ExtractorCandidate {
	return ExtractorCandidate{
		Schema: ExtractorCandidateSchema, Kind: strings.TrimSpace(kind),
		Role: strings.TrimSpace(role), Text: text, SourceRefs: refs,
	}
}

func ValidateExtractorCandidate(candidate ExtractorCandidate) error {
	if candidate.Schema != ExtractorCandidateSchema {
		return fmt.Errorf("extractor candidate schema must be %s", ExtractorCandidateSchema)
	}
	if strings.TrimSpace(candidate.Kind) == "" {
		return fmt.Errorf("extractor candidate kind is required")
	}
	if strings.TrimSpace(candidate.Text) == "" {
		return fmt.Errorf("extractor candidate text is required")
	}
	if len(candidate.SourceRefs) == 0 {
		return fmt.Errorf("extractor candidate must have at least one source_ref")
	}
	for _, ref := range candidate.SourceRefs {
		if !core.KnownTool(ref.Tool) {
			return fmt.Errorf("extractor candidate source_ref uses unknown tool %q", ref.Tool)
		}
		if strings.TrimSpace(ref.SessionID) == "" || strings.TrimSpace(ref.RecordID) == "" {
			return fmt.Errorf("extractor candidate source_ref requires session_id and record_id")
		}
	}
	return nil
}
