// Package bundle creates validated skill, flow and corpus outputs.
package bundle

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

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

type skillLocation struct {
	root string
	name string
}

func validateSkillName(name string) error {
	if name == "" {
		return fmt.Errorf("skill name is required")
	}
	if !utf8.ValidString(name) || name != strings.TrimSpace(name) ||
		name == "." || name == ".." || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, ':') ||
		!filepath.IsLocal(name) || filepath.Base(name) != name {
		return fmt.Errorf("skill name must be a bundle folder name")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("skill name must be a bundle folder name")
		}
	}
	base := name
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	base = strings.ToLower(base)
	if base == "con" || base == "prn" || base == "aux" || base == "nul" {
		return fmt.Errorf("skill name must be a bundle folder name")
	}
	for i := 1; i <= 9; i++ {
		suffix := fmt.Sprintf("%d", i)
		if base == "com"+suffix || base == "lpt"+suffix {
			return fmt.Errorf("skill name must be a bundle folder name")
		}
	}
	return nil
}

func skillAlias(name string) string {
	if strings.HasPrefix(name, "midden-") {
		return strings.TrimPrefix(name, "midden-")
	}
	return "midden-" + name
}

func skillRoot(path string, required bool) (string, error) {
	if strings.TrimSpace(path) == "" {
		if required {
			return "", fmt.Errorf("skill source root is required")
		}
		return "", nil
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		if os.IsNotExist(err) {
			if required {
				return "", fmt.Errorf("skill source root not found: %s", absolute)
			}
			return "", nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("skill source root must not be a symlink")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill source root must be a folder")
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func resolveInSkillRoot(root, name string) (skillLocation, bool, error) {
	candidates := []string{name}
	alias := skillAlias(name)
	if alias != name && validateSkillName(alias) == nil {
		candidates = append(candidates, alias)
	}
	for _, candidate := range candidates {
		dir := filepath.Join(root, candidate)
		info, err := os.Lstat(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return skillLocation{}, false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return skillLocation{}, false, fmt.Errorf("skill bundle must not be a symlink: %s", candidate)
		}
		if !info.IsDir() {
			return skillLocation{}, false, fmt.Errorf("skill bundle must be a folder: %s", candidate)
		}
		skillFile := filepath.Join(dir, "SKILL.md")
		skillInfo, err := os.Lstat(skillFile)
		if err != nil {
			if os.IsNotExist(err) {
				return skillLocation{}, false, fmt.Errorf("skill bundle has no SKILL.md: %s", candidate)
			}
			return skillLocation{}, false, err
		}
		if skillInfo.Mode()&os.ModeSymlink != 0 || !skillInfo.Mode().IsRegular() {
			return skillLocation{}, false, fmt.Errorf("skill bundle has no ordinary SKILL.md: %s", candidate)
		}
		return skillLocation{root: root, name: candidate}, true, nil
	}
	return skillLocation{}, false, nil
}

func resolveSkillLocation(explicitSkills, skill, executable string) (skillLocation, error) {
	if err := validateSkillName(skill); err != nil {
		return skillLocation{}, err
	}

	if explicitSkills != "" {
		root, err := skillRoot(explicitSkills, true)
		if err != nil {
			return skillLocation{}, err
		}
		location, found, err := resolveInSkillRoot(root, skill)
		if err != nil {
			return skillLocation{}, err
		}
		if found {
			return location, nil
		}
		return skillLocation{}, fmt.Errorf("skill bundle not found: %s", skill)
	}

	if executable == "" {
		executable, _ = os.Executable()
	}
	if executable == "" {
		return skillLocation{}, fmt.Errorf("resolved Midden executable unavailable")
	}
	executable, err := filepath.Abs(executable)
	if err != nil {
		return skillLocation{}, err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return skillLocation{}, err
	}
	installed, err := skillRoot(filepath.Join(filepath.Dir(executable), "skills"), false)
	if err != nil {
		return skillLocation{}, err
	}
	if installed != "" {
		location, found, err := resolveInSkillRoot(installed, skill)
		if err != nil {
			return skillLocation{}, err
		}
		if found {
			return location, nil
		}
	}

	// A similarly named bundles folder in the person's project isn't an
	// implicit source of installed skills. Other roots require --skills.
	mod, err := os.Open("go.mod")
	if err != nil {
		return skillLocation{}, fmt.Errorf("skill bundle not found: %s (use --skills for a local skill directory)", skill)
	}
	defer mod.Close()
	line, _, _ := bufio.NewReader(mod).ReadLine()
	if string(line) != "module github.com/kayiik/midden" {
		return skillLocation{}, fmt.Errorf("skill bundle not found: %s (use --skills for a local skill directory)", skill)
	}
	checkout, err := skillRoot("bundles", false)
	if err != nil {
		return skillLocation{}, err
	}
	if checkout != "" && filepath.Clean(checkout) != filepath.Clean(installed) {
		location, found, err := resolveInSkillRoot(checkout, skill)
		if err != nil {
			return skillLocation{}, err
		}
		if found {
			return location, nil
		}
	}
	return skillLocation{}, fmt.Errorf("skill bundle not found: %s", skill)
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
		report.filter(record)
	}
	return report
}

func (report *RedactionReport) filter(record material.Record) redact.Result {
	result := redact.Text(record.Text)
	if record.Redacted {
		// A collection retains the flag, not the original matches or their values.
		result.Redacted = true
		report.Findings++
		report.Rules["source_redacted"]++
	}
	for _, finding := range result.Findings {
		report.Findings += finding.Count
		report.Rules[finding.Rule] += finding.Count
	}
	return result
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
	location, err := resolveSkillLocation(skillsRoot, skill, "")
	if err != nil {
		return result, err
	}
	skill = location.name
	records, manifest, err := evidence(collection)
	if err != nil {
		return result, err
	}
	skillDigest, err := skillDigest(location.root, skill)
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
	if err = copySkill(location.root, skill, temp); err != nil {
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
