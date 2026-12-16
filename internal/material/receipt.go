package material

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const ReceiptSchema = "midden.receipt/v1"

type Receipt struct {
	Schema         string    `json:"schema"`
	Artifact       string    `json:"artifact"`
	ArtifactDigest string    `json:"artifact_digest"`
	Sources        string    `json:"sources"`
	ManifestDigest string    `json:"source_manifest_digest"`
	Records        int       `json:"source_records"`
	Created        time.Time `json:"created"`
	Scope          string    `json:"verification_scope"`
}

type ReceiptVerification struct {
	Valid    bool     `json:"valid"`
	Problems []string `json:"problems"`
	Scope    string   `json:"verification_scope"`
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
		return "", fmt.Errorf("receipt input must be a regular file of at most 256 MiB")
	}
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(file, (256<<20)+1))
	if err != nil {
		return "", err
	}
	if count > 256<<20 {
		return "", fmt.Errorf("receipt input grew beyond its limit")
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

// CreateReceipt references one verified collection from several outputs.
// Relative references let artifacts, sidecars and sources travel together.
func CreateReceipt(artifact, sources, base string) (Receipt, error) {
	var result Receipt
	artifact, err := filepath.Abs(artifact)
	if err != nil {
		return result, err
	}
	sources, err = filepath.Abs(sources)
	if err != nil {
		return result, err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return result, err
	}
	digest, err := fileDigest(artifact)
	if err != nil {
		return result, err
	}
	manifest := filepath.Join(sources, "manifest.json")
	before, err := fileDigest(manifest)
	if err != nil {
		return result, err
	}
	verified, err := Verify(sources)
	if err != nil || !verified.Valid {
		return result, fmt.Errorf("source collection failed verification")
	}
	after, err := fileDigest(manifest)
	if err != nil || before != after {
		return result, fmt.Errorf("source manifest changed during verification")
	}
	artifactRef, err := filepath.Rel(base, artifact)
	if err != nil {
		return result, fmt.Errorf("artifact and receipt must share a filesystem root")
	}
	sourcesRef, err := filepath.Rel(base, sources)
	if err != nil {
		return result, fmt.Errorf("sources and receipt must share a filesystem root")
	}
	return Receipt{ReceiptSchema, filepath.ToSlash(artifactRef), digest, filepath.ToSlash(sourcesRef), before, verified.RecordCount, time.Now().UTC(),
		"Artifact bytes and source-collection integrity only. Citations, factual claims, content quality and privacy need their own checks."}, nil
}

func VerifyReceipt(path string) (ReceiptVerification, error) {
	result := ReceiptVerification{Problems: []string{}, Scope: "Current artifact bytes and source-collection integrity."}
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	raw, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	file.Close()
	if err != nil || len(raw) > 64<<10 {
		return result, fmt.Errorf("receipt exceeds its readable limit")
	}
	var receipt Receipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.Schema != ReceiptSchema || receipt.Artifact == "" || receipt.Sources == "" {
		return result, fmt.Errorf("invalid receipt schema or references")
	}
	base := filepath.Dir(path)
	artifact := filepath.Join(base, filepath.FromSlash(receipt.Artifact))
	sources := filepath.Join(base, filepath.FromSlash(receipt.Sources))
	if digest, err := fileDigest(artifact); err != nil || digest != receipt.ArtifactDigest {
		result.Problems = append(result.Problems, "Artifact is missing or its bytes changed.")
	}
	if digest, err := fileDigest(filepath.Join(sources, "manifest.json")); err != nil || digest != receipt.ManifestDigest {
		result.Problems = append(result.Problems, "Source manifest is missing or changed.")
	}
	if report, err := Verify(sources); err != nil || !report.Valid || report.RecordCount != receipt.Records {
		result.Problems = append(result.Problems, "Source collection integrity check failed.")
	}
	result.Valid = len(result.Problems) == 0
	return result, nil
}
