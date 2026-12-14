// Package contextpack creates deterministic, budgeted evidence selections.
package contextpack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/redact"
)

const Schema = "midden.context-pack/v1"

type Record struct {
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

type Manifest struct {
	Schema           string   `json:"schema"`
	Collection       string   `json:"collection"`
	CollectionDigest string   `json:"collection_digest"`
	PrivacyTier      string   `json:"privacy_tier"`
	TokenBudget      int64    `json:"token_budget"`
	EstimatedTokens  int64    `json:"estimated_tokens"`
	RecordsSelected  int      `json:"records_selected"`
	RecordsExcluded  int      `json:"records_excluded"`
	PrivacyExcluded  int      `json:"privacy_excluded"`
	Records          []Record `json:"records"`
	RepeatKey        string   `json:"repeat_key"`
}

type EvalDelta struct {
	FullTokens       int64   `json:"full_tokens"`
	PackTokens       int64   `json:"pack_tokens"`
	SavedTokens      int64   `json:"saved_tokens"`
	CompressionRatio float64 `json:"compression_ratio"`
	Measurable       bool    `json:"measurable"`
}

func estimateTokens(text string) int64 {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return 0
	}
	return int64((len(runes) + 3) / 4)
}

func stableID(record material.Record) string {
	prefix := string(record.Source.Tool) + ":" + record.Source.ID + ":"
	if strings.HasPrefix(record.ID, prefix) {
		return record.ID
	}
	return prefix + record.ID
}

// EvalDelta compares full evidence with a pack. A meaningful reduction is
// measurable only when the pack selected fewer tokens.
func MeasureEval(fullTokens, packTokens int64) EvalDelta {
	if fullTokens < 0 {
		fullTokens = 0
	}
	if packTokens < 0 {
		packTokens = 0
	}
	saved := fullTokens - packTokens
	if saved < 0 {
		saved = 0
	}
	ratio := float64(0)
	if fullTokens > 0 {
		ratio = float64(packTokens) / float64(fullTokens)
	}
	return EvalDelta{
		FullTokens: fullTokens, PackTokens: packTokens,
		SavedTokens: saved, CompressionRatio: ratio,
		Measurable: fullTokens > 0 && packTokens < fullTokens,
	}
}

// Create verifies a collection, excludes private evidence before selection,
// and fills a token budget in deterministic source order.
func Create(collection, out, privacy string, budget int64) (Manifest, error) {
	manifest := Manifest{Schema: Schema, Collection: collection, PrivacyTier: privacy, TokenBudget: budget, Records: []Record{}}
	switch privacy {
	case "public", "team", "private":
	default:
		return manifest, fmt.Errorf("context privacy tier must be public, team or private")
	}
	if budget < 1 || budget > 1<<20 {
		return manifest, fmt.Errorf("context pack token budget must be 1..1048576")
	}
	report, err := material.Verify(collection)
	if err != nil {
		return manifest, err
	}
	if !report.Valid {
		return manifest, fmt.Errorf("source collection failed verification")
	}
	records, collectionManifest, err := material.ReadCollectionWithManifest(collection)
	if err != nil {
		return manifest, err
	}
	if len(records) == 0 {
		return manifest, fmt.Errorf("context pack collection must contain at least one record")
	}
	sort.Slice(records, func(i, j int) bool {
		a, b := stableID(records[i]), stableID(records[j])
		return a < b
	})

	selected := []Record{}
	privacyExcluded := 0
	excluded := 0
	var total int64
	for _, record := range records {
		redacted := redact.Text(record.Text)
		if privacy == "private" && (record.Redacted || redacted.Redacted) {
			privacyExcluded++
			excluded++
			continue
		}
		tokens := estimateTokens(redacted.Text)
		if total+tokens > budget {
			excluded++
			continue
		}
		selected = append(selected, Record{
			ID:              stableID(record),
			SourceTool:      string(record.Source.Tool),
			SourceSession:   record.Source.ID,
			SourceDigest:    record.Reference.SourceDigest,
			RecordIndex:     record.Reference.RecordIndex,
			Text:            redacted.Text,
			EstimatedTokens: tokens,
			Rationale:       "Selected in deterministic source/record order within the privacy policy and token budget.",
			Redacted:        redacted.Redacted,
		})
		total += tokens
	}
	if len(selected) == 0 {
		return manifest, fmt.Errorf("privacy and token policy selected zero context records")
	}
	manifest.CollectionDigest = collectionManifest.RecordsDigest
	manifest.EstimatedTokens = total
	manifest.RecordsSelected = len(selected)
	manifest.RecordsExcluded = excluded
	manifest.PrivacyExcluded = privacyExcluded
	manifest.Records = selected
	raw, err := json.Marshal(manifest)
	if err != nil {
		return manifest, err
	}
	sum := sha256.Sum256(raw)
	manifest.RepeatKey = "sha256:" + hex.EncodeToString(sum[:])
	raw, err = json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return manifest, err
	}
	if _, err = os.Lstat(out); err == nil {
		return manifest, fmt.Errorf("context pack output already exists: %s", out)
	} else if !os.IsNotExist(err) {
		return manifest, err
	}
	raw = append(raw, '\n')
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return manifest, err
	}
	_, err = file.Write(raw)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(out)
		return manifest, err
	}
	return manifest, nil
}
