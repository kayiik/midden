package bundle

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/kayiik/midden/internal/redact"
	"os"
	"path/filepath"
	"sort"
)

const CorpusSchema = "midden.corpus/v1"
const CorpusConsentSchema = "midden.corpus-consent/v1"

type CorpusRecord struct {
	ID            string `json:"id"`
	Split         string `json:"split"`
	SourceTool    string `json:"source_tool"`
	SourceSession string `json:"source_session"`
	SourceDigest  string `json:"source_digest"`
	RecordID      string `json:"record_id"`
	Text          string `json:"text"`
	Redacted      bool   `json:"redacted"`
}

type CorpusManifest struct {
	Schema           string          `json:"schema"`
	Collection       string          `json:"collection"`
	CollectionDigest string          `json:"collection_digest"`
	PrivacyTier      string          `json:"privacy_tier"`
	Seed             int64           `json:"seed"`
	RecordCount      int             `json:"record_count"`
	SplitCounts      map[string]int  `json:"split_counts"`
	StableIDs        bool            `json:"stable_ids"`
	Redaction        RedactionReport `json:"redaction"`
	ConsentStatus    string          `json:"consent_status"`
	RepeatKey        string          `json:"repeat_key"`
}

type CorpusConsent struct {
	Schema         string `json:"schema"`
	Status         string `json:"status"`
	OperatorAction string `json:"operator_action"`
	PrivacyTier    string `json:"privacy_tier"`
	Collection     string `json:"collection"`
}

func splitFor(seed int64, id string) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", seed, id)))
	value := binary.BigEndian.Uint64(hash[:8])
	n := value % 100
	switch {
	case n < 80:
		return "train"
	case n < 90:
		return "validation"
	default:
		return "test"
	}
}

// CreateCorpus verifies the collection, assigns stable IDs and deterministic
// splits, and writes an explicit pending-consent manifest.
func CreateCorpus(collection, out, privacy string, seed int64) (SkillBundleResult, error) {
	result := SkillBundleResult{}
	switch privacy {
	case "public", "team", "private":
	default:
		return result, fmt.Errorf("corpus privacy tier must be public, team or private")
	}
	records, manifest, err := evidence(collection)
	if err != nil {
		return result, err
	}
	if _, err = os.Lstat(out); err == nil {
		return result, fmt.Errorf("corpus output already exists: %s", out)
	} else if !os.IsNotExist(err) {
		return result, err
	}
	parent := filepath.Dir(out)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return result, err
	}
	temp, err := os.MkdirTemp(parent, ".midden-corpus-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)

	corpusRecords := make([]CorpusRecord, 0, len(records))
	redaction := RedactionReport{Records: len(records), Rules: map[string]int{}}
	splitCounts := map[string]int{"train": 0, "validation": 0, "test": 0}
	for _, record := range records {
		rawID := string(record.Source.Tool) + ":" + record.Source.ID + ":" + record.Reference.SourceDigest + ":" + record.ID
		sum := sha256.Sum256([]byte(rawID))
		id := "sha256:" + hex.EncodeToString(sum[:])
		split := splitFor(seed, id)
		splitCounts[split]++
		redacted := redact.Text(record.Text)
		if redacted.Redacted {
			redaction.Findings += len(redacted.Findings)
		}
		for _, finding := range redacted.Findings {
			redaction.Rules[finding.Rule] += finding.Count
		}
		corpusRecords = append(corpusRecords, CorpusRecord{
			ID: id, Split: split,
			SourceTool:    string(record.Source.Tool),
			SourceSession: record.Source.ID,
			SourceDigest:  record.Reference.SourceDigest,
			RecordID:      record.ID,
			Text:          redacted.Text, Redacted: redacted.Redacted,
		})
	}
	sort.Slice(corpusRecords, func(i, j int) bool {
		return corpusRecords[i].ID < corpusRecords[j].ID
	})

	corpusPath := filepath.Join(temp, "corpus.jsonl")
	file, err := os.OpenFile(corpusPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, err
	}
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(true)
	for _, record := range corpusRecords {
		if err = encoder.Encode(record); err != nil {
			file.Close()
			return result, err
		}
	}
	if err = file.Close(); err != nil {
		return result, err
	}

	repeatInput, _ := json.Marshal(corpusRecords)
	repeatHash := digestBytes(append(repeatInput, []byte(fmt.Sprintf("%d\x00%s", seed, privacy))...))
	corpusManifest := CorpusManifest{
		Schema: CorpusSchema, Collection: collection,
		CollectionDigest: manifest.RecordsDigest, PrivacyTier: privacy,
		Seed: seed, RecordCount: len(corpusRecords),
		SplitCounts: splitCounts, StableIDs: true,
		Redaction: redaction, ConsentStatus: "pending",
		RepeatKey: repeatHash,
	}
	if err = writeJSON(filepath.Join(temp, "manifest.json"), corpusManifest); err != nil {
		return result, err
	}
	consent := CorpusConsent{
		Schema: CorpusConsentSchema, Status: "pending",
		OperatorAction: "Review redaction, privacy, consent and source rights before training or sharing.",
		PrivacyTier:    privacy, Collection: collection,
	}
	if err = writeJSON(filepath.Join(temp, "consent.json"), consent); err != nil {
		return result, err
	}
	if err = os.Rename(temp, out); err != nil {
		return result, err
	}
	result.Path = out
	result.Manifest = filepath.Join(out, "manifest.json")
	result.RepeatKey = repeatHash
	return result, nil
}
