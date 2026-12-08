// Package bundle creates validated skill, flow and corpus outputs.
package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/redact"
)

const SkillBundleSchema = "midden.skill-bundle/v1"

type RedactionReport struct {
	Records  int            `json:"records"`
	Findings int            `json:"findings"`
	Rules    map[string]int `json:"rules"`
}

type SkillBundleManifest struct {
	Schema           string          `json:"schema"`
	Skill            string          `json:"skill"`
	Collection       string          `json:"collection"`
	CollectionDigest string          `json:"collection_digest"`
	RecordCount      int             `json:"record_count"`
	SourceCount      int             `json:"source_count"`
	SkillDigest      string          `json:"skill_digest"`
	RepeatKey        string          `json:"repeat_key"`
	Redaction        RedactionReport `json:"redaction"`
}

type SkillBundleResult struct {
	Path      string `json:"path"`
	Manifest  string `json:"manifest"`
	RepeatKey string `json:"repeat_key"`
}

func evidence(collection string) ([]material.Record, material.CollectionManifest, error) {
	report, err := material.Verify(collection)
	if err != nil {
		return nil, material.CollectionManifest{}, err
	}
	if !report.Valid {
		return nil, material.CollectionManifest{}, fmt.Errorf("source collection failed verification")
	}
	records, manifest, err := material.ReadCollectionWithManifest(collection)
	if err != nil {
		return nil, material.CollectionManifest{}, err
	}
	if len(records) == 0 {
		return nil, material.CollectionManifest{}, fmt.Errorf("bundle collection must contain at least one record")
	}
	return records, manifest, nil
}

func redactionReport(records []material.Record) RedactionReport {
	report := RedactionReport{Records: len(records), Rules: map[string]int{}}
	for _, record := range records {
		result := redact.Text(record.Text)
		if result.Redacted {
			report.Findings += len(result.Findings)
		}
		for _, finding := range result.Findings {
			report.Rules[finding.Rule] += finding.Count
		}
	}
	return report
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func skillDigest(root, skill string) (string, error) {
	dir := filepath.Join(root, skill)
	info, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("skill bundle not found: %s", skill)
	}
	if info.Mode().IsRegular() == false && !info.IsDir() {
		return "", fmt.Errorf("skill bundle must be a regular folder")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill bundle must be a folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		return "", fmt.Errorf("skill bundle has no SKILL.md")
	}
	files := []string{}
	err = filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("skill bundle contains a symlink")
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	for _, path := range files {
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return "", err
		}
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() || stat.Size() > 8<<20 {
			file.Close()
			return "", fmt.Errorf("skill file must be regular and at most 8 MiB")
		}
		h.Write([]byte(filepath.ToSlash(relative)))
		h.Write([]byte{0})
		_, err = io.Copy(h, file)
		file.Close()
		if err != nil {
			return "", err
		}
		h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func copySkill(root, skill, destination string) error {
	source := filepath.Join(root, skill)
	target := filepath.Join(destination, "skill")
	if err := os.MkdirAll(target, 0700); err != nil {
		return err
	}
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		dst := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(dst, 0700)
		}
		info, err := entry.Info()
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("skill bundle contains an unsupported file entry")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(raw) > 8<<20 {
			return fmt.Errorf("skill file exceeds 8 MiB")
		}
		return os.WriteFile(dst, raw, 0600)
	})
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0600)
}

// CreateSkillBundle validates a source collection and packages one skill
// folder into a deterministic, ordinary-file bundle.
func CreateSkillBundle(skillsRoot, skill, collection, out string) (SkillBundleResult, error) {
	result := SkillBundleResult{}
	skill = strings.TrimSpace(skill)
	if skill == "" {
		return result, fmt.Errorf("skill name is required")
	}
	if strings.Contains(skill, `/`) || strings.Contains(skill, `\`) || skill == "." || skill == ".." {
		return result, fmt.Errorf("skill name must be a bundle folder name")
	}
	records, manifest, err := evidence(collection)
	if err != nil {
		return result, err
	}
	skillDigest, err := skillDigest(skillsRoot, skill)
	if err != nil {
		return result, err
	}
	if _, err := os.Lstat(out); err == nil {
		return result, fmt.Errorf("bundle output already exists: %s", out)
	} else if !os.IsNotExist(err) {
		return result, err
	}
	parent := filepath.Dir(out)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return result, err
	}
	temp, err := os.MkdirTemp(parent, ".midden-bundle-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)
	if err = copySkill(skillsRoot, skill, temp); err != nil {
		return result, err
	}
	repeatHash := sha256.Sum256([]byte(skillDigest + "\x00" + manifest.RecordsDigest))
	repeatKey := "sha256:" + hex.EncodeToString(repeatHash[:])
	bundleManifest := SkillBundleManifest{
		Schema: SkillBundleSchema, Skill: skill, Collection: collection,
		CollectionDigest: manifest.RecordsDigest,
		RecordCount:      len(records), SourceCount: len(manifest.Sources),
		SkillDigest: skillDigest, RepeatKey: repeatKey,
		Redaction: redactionReport(records),
	}
	manifestPath := filepath.Join(temp, "bundle.json")
	if err = writeJSON(manifestPath, bundleManifest); err != nil {
		return result, err
	}
	if err = os.Rename(temp, out); err != nil {
		return result, err
	}
	result.Path = out
	result.Manifest = filepath.Join(out, "bundle.json")
	result.RepeatKey = repeatKey
	return result, nil
}
