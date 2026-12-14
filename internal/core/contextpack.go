package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const ContextPackSchema = "midden.context-pack/v1"

type ContextRecord struct {
	ID              string `json:"id"`
	SourceTool      string `json:"source_tool"`
	SourceSession   string `json:"source_session"`
	SourceDigest    string `json:"source_digest"`
	RecordIndex     int64  `json:"record_index"`
	Text            string `json:"text"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	Rationale       string `json:"rationale"`
	Redacted        bool   `json:"redacted"`
}

type ContextPack struct {
	Schema           string          `json:"schema"`
	Collection       string          `json:"collection"`
	CollectionDigest string          `json:"collection_digest"`
	PrivacyTier      string          `json:"privacy_tier"`
	TokenBudget      int64           `json:"token_budget"`
	EstimatedTokens  int64           `json:"estimated_tokens"`
	RecordsSelected  int             `json:"records_selected"`
	RecordsExcluded  int             `json:"records_excluded"`
	PrivacyExcluded  int             `json:"privacy_excluded"`
	Records          []ContextRecord `json:"records"`
	RepeatKey        string          `json:"repeat_key"`
}

// The v1 key covers the complete selection with an empty repeat_key field.
func (pack ContextPack) ComputeRepeatKey() (string, error) {
	pack.RepeatKey = ""
	raw, err := json.Marshal(pack)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
