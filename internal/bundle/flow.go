package bundle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const FlowIntentSchema = "midden.flow-intent/v1"
const FlowBundleSchema = "midden.flow-bundle/v1"

type FlowIntent struct {
	Schema      string   `json:"schema"`
	Name        string   `json:"name"`
	Intent      string   `json:"intent"`
	PrivacyTier string   `json:"privacy_tier"`
	ProofGates  []string `json:"proof_gates"`
	Rollback    string   `json:"rollback"`
	Output      string   `json:"output,omitempty"`
}

type FlowBundleManifest struct {
	Schema           string          `json:"schema"`
	Name             string          `json:"name"`
	Collection       string          `json:"collection"`
	CollectionDigest string          `json:"collection_digest"`
	RecordCount      int             `json:"record_count"`
	SourceCount      int             `json:"source_count"`
	PrivacyTier      string          `json:"privacy_tier"`
	ProofGates       []string        `json:"proof_gates"`
	Rollback         string          `json:"rollback"`
	Output           string          `json:"output,omitempty"`
	Redaction        RedactionReport `json:"redaction"`
	RepeatKey        string          `json:"repeat_key"`
}

func validateFlowIntent(intent FlowIntent) error {
	if intent.Schema != FlowIntentSchema {
		return fmt.Errorf("flow intent schema must be %s", FlowIntentSchema)
	}
	if strings.TrimSpace(intent.Name) == "" {
		return fmt.Errorf("flow intent name is required")
	}
	if strings.TrimSpace(intent.Intent) == "" {
		return fmt.Errorf("structured flow intent text is required")
	}
	switch intent.PrivacyTier {
	case "public", "team", "private":
	default:
		return fmt.Errorf("flow privacy tier must be public, team or private")
	}
	if len(intent.ProofGates) == 0 {
		return fmt.Errorf("flow bundle requires at least one proof gate")
	}
	for _, gate := range intent.ProofGates {
		if strings.TrimSpace(gate) == "" {
			return fmt.Errorf("flow proof gate cannot be empty")
		}
	}
	if strings.TrimSpace(intent.Rollback) == "" {
		return fmt.Errorf("flow rollback procedure is required")
	}
	return nil
}

// CreateFlowBundle validates a structured flow intent and a verified collection.
func CreateFlowBundle(intentPath, collection, out string) (SkillBundleResult, error) {
	result := SkillBundleResult{}
	raw, err := os.ReadFile(intentPath)
	if err != nil {
		return result, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var intent FlowIntent
	if err = decoder.Decode(&intent); err != nil {
		return result, fmt.Errorf("invalid flow intent: %w", err)
	}
	if err = validateFlowIntent(intent); err != nil {
		return result, err
	}
	records, manifest, err := evidence(collection)
	if err != nil {
		return result, err
	}
	if _, err = os.Lstat(out); err == nil {
		return result, fmt.Errorf("bundle output already exists: %s", out)
	} else if !os.IsNotExist(err) {
		return result, err
	}
	parent := filepath.Dir(out)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return result, err
	}
	temp, err := os.MkdirTemp(parent, ".midden-flow-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)
	if err = writeJSON(filepath.Join(temp, "intent.json"), intent); err != nil {
		return result, err
	}
	repeatRaw, _ := json.Marshal(intent)
	repeatHash := digestBytes(append(repeatRaw, []byte(manifest.RecordsDigest)...))
	flow := FlowBundleManifest{
		Schema: FlowBundleSchema, Name: intent.Name, Collection: collection,
		CollectionDigest: manifest.RecordsDigest,
		RecordCount:      len(records), SourceCount: len(manifest.Sources),
		PrivacyTier: intent.PrivacyTier, ProofGates: intent.ProofGates,
		Rollback: intent.Rollback, Output: intent.Output,
		Redaction: redactionReport(records), RepeatKey: repeatHash,
	}
	manifestPath := filepath.Join(temp, "flow-bundle.json")
	if err = writeJSON(manifestPath, flow); err != nil {
		return result, err
	}
	if err = os.Rename(temp, out); err != nil {
		return result, err
	}
	result.Path = out
	result.Manifest = filepath.Join(out, "flow-bundle.json")
	result.RepeatKey = repeatHash
	return result, nil
}
