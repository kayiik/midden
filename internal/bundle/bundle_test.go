package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
)

func syntheticCollection(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "claude")
	project := filepath.Join(store, "projects", "synthetic")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "bundle-session.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encoder := json.NewEncoder(file)
	for i := 0; i < 4; i++ {
		text := "Synthetic evidence turn " + string(rune('A'+i)) + "."
		if i == 0 {
			text += ` API_KEY="synthetic-data"`
		}
		record := map[string]any{
			"type":      "assistant",
			"cwd":       root,
			"sessionId": "bundle-session",
			"timestamp": time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
			"message": map[string]string{
				"role":    "assistant",
				"content": text,
			},
		}
		if err = encoder.Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	service := material.Service{
		State: filepath.Join(root, "midden"),
		Roots: adapter.Roots{Claude: store, Strict: true},
	}
	view, err := service.Open(material.Source{Tool: core.ToolClaude, ID: "bundle-session"}, material.ReadOptions{Limit: 10, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	collection := filepath.Join(root, "sources")
	if _, err = service.Collect(material.CollectOptions{Views: []string{view.ID}, Out: collection}); err != nil {
		t.Fatal(err)
	}
	return collection
}

func createSkillRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	skill := filepath.Join(root, "short-form")
	if err := os.MkdirAll(skill, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# Synthetic short-form skill\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSkillAndFlowBundlesRepeatAndFailClosed(t *testing.T) {
	collection := syntheticCollection(t)
	skills := createSkillRoot(t)
	first, err := CreateSkillBundle(skills, "short-form", collection, filepath.Join(t.TempDir(), "skill-one"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateSkillBundle(skills, "short-form", collection, filepath.Join(t.TempDir(), "skill-two"))
	if err != nil {
		t.Fatal(err)
	}
	if first.RepeatKey != second.RepeatKey {
		t.Fatalf("same skill and collection had different repeat keys: %s != %s", first.RepeatKey, second.RepeatKey)
	}
	if _, err = CreateSkillBundle(skills, "missing", collection, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing skill bundle passed")
	}

	intent := filepath.Join(t.TempDir(), "flow.json")
	raw := []byte(`{"schema":"midden.flow-intent/v1","name":"release-flow","intent":"Summarize the synthetic delivery.","privacy_tier":"team","proof_gates":["Collection verifies","Repeated output passes"],"rollback":"Stop and preserve the collection.","output":"release.md"}`)
	if err = os.WriteFile(intent, raw, 0600); err != nil {
		t.Fatal(err)
	}
	flow, err := CreateFlowBundle(intent, collection, filepath.Join(t.TempDir(), "flow"))
	if err != nil {
		t.Fatal(err)
	}
	if flow.RepeatKey == "" {
		t.Fatal("flow bundle did not receive a repeat key")
	}
	invalid := filepath.Join(t.TempDir(), "invalid-flow.json")
	if err = os.WriteFile(invalid, []byte(`{"schema":"midden.flow-intent/v1","name":"bad","intent":"bad","privacy_tier":"team","proof_gates":["one"],"rollback":"none","unknown":"not allowed"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = CreateFlowBundle(invalid, collection, filepath.Join(t.TempDir(), "bad-flow")); err == nil {
		t.Fatal("unknown flow intent field passed")
	}
}

func TestCorpusExportStableSplitsConsentAndRedaction(t *testing.T) {
	collection := syntheticCollection(t)
	first, err := CreateCorpus(collection, filepath.Join(t.TempDir(), "corpus-one"), "private", 42)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateCorpus(collection, filepath.Join(t.TempDir(), "corpus-two"), "private", 42)
	if err != nil {
		t.Fatal(err)
	}
	if first.RepeatKey != second.RepeatKey {
		t.Fatalf("deterministic corpus changed repeat key: %s != %s", first.RepeatKey, second.RepeatKey)
	}
	raw, err := os.ReadFile(filepath.Join(first.Path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest CorpusManifest
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if !manifest.StableIDs || manifest.ConsentStatus != "pending" {
		t.Fatalf("corpus manifest lacks deterministic consent contract: %+v", manifest)
	}
	corpus, err := os.ReadFile(filepath.Join(first.Path, "corpus.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(corpus), "synthetic-data") || strings.Count(string(corpus), `"redacted":true`) != 1 ||
		manifest.Redaction.Findings != 1 || manifest.Redaction.Rules["source_redacted"] != 1 {
		t.Fatalf("corpus lost the original redaction: %+v", manifest.Redaction)
	}
	if sum := manifest.SplitCounts["train"] + manifest.SplitCounts["validation"] + manifest.SplitCounts["test"]; sum != manifest.RecordCount {
		t.Fatalf("corpus split counts do not cover records: %+v", manifest.SplitCounts)
	}
	consent, err := os.ReadFile(filepath.Join(first.Path, "consent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(consent), `"status": "pending"`) {
		t.Fatalf("consent manifest was not pending: %s", consent)
	}
}

func TestThreeBuilderSkillsDriveCommandsAndRepeat(t *testing.T) {
	bundlesDir := filepath.Join("..", "..", "bundles")
	want := map[string]string{
		"skill-builder":  "midden skill bundle",
		"flow-builder":   "midden flow bundle",
		"corpus-builder": "midden corpus export",
	}
	for folder, cmd := range want {
		raw, err := os.ReadFile(filepath.Join(bundlesDir, folder, "SKILL.md"))
		if err != nil {
			t.Fatalf("missing builder skill %s/SKILL.md: %v", folder, err)
		}
		if !strings.Contains(string(raw), cmd) {
			t.Fatalf("builder skill %s does not invoke %q", folder, cmd)
		}
	}

	// Prove a real builder skill folder produces a passing bundle twice in a row.
	collection := syntheticCollection(t)
	first, err := CreateSkillBundle(bundlesDir, "skill-builder", collection, filepath.Join(t.TempDir(), "builder-1"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateSkillBundle(bundlesDir, "skill-builder", collection, filepath.Join(t.TempDir(), "builder-2"))
	if err != nil {
		t.Fatal(err)
	}
	if first.RepeatKey != second.RepeatKey || first.RepeatKey == "" {
		t.Fatalf("builder skill bundle did not repeat deterministically: %q vs %q", first.RepeatKey, second.RepeatKey)
	}
}

func writeSkillFolder(t *testing.T, root, folder string) {
	t.Helper()
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Skill\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSkillResolutionExplicitExactAndAlias(t *testing.T) {
	root := t.TempDir()
	writeSkillFolder(t, root, "short-form")
	writeSkillFolder(t, root, "midden-short-form")

	location, err := resolveSkillLocation(root, "midden-short-form", "")
	if err != nil {
		t.Fatal(err)
	}
	if location.name != "midden-short-form" {
		t.Fatalf("exact name did not win: %+v", location)
	}
	location, err = resolveSkillLocation(root, "short-form", "")
	if err != nil {
		t.Fatal(err)
	}
	if location.name != "short-form" {
		t.Fatalf("exact short-form name did not win: %+v", location)
	}

	aliasOnly := t.TempDir()
	writeSkillFolder(t, aliasOnly, "short-form")
	location, err = resolveSkillLocation(aliasOnly, "midden-short-form", "")
	if err != nil {
		t.Fatal(err)
	}
	if location.name != "short-form" {
		t.Fatalf("source alias did not resolve: %+v", location)
	}
}

func TestSkillResolutionInstalledThenCheckoutAndExplicitOverride(t *testing.T) {
	// Windows can spell TEMP differently from the canonical path returned by the resolver.
	tempRoot := func() string {
		t.Helper()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return root
	}
	install := tempRoot()
	executable := filepath.Join(install, "midden")
	if err := os.WriteFile(executable, []byte("fixture executable"), 0700); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(install, "skills")
	writeSkillFolder(t, installed, "midden-alpha")

	cwd := tempRoot()
	checkout := filepath.Join(cwd, "bundles")
	writeSkillFolder(t, checkout, "alpha")
	writeSkillFolder(t, checkout, "beta")
	t.Chdir(cwd)

	location, err := resolveSkillLocation("", "alpha", executable)
	if err != nil {
		t.Fatal(err)
	}
	if location.root != installed || location.name != "midden-alpha" {
		t.Fatalf("installed alias did not win before cwd: %+v", location)
	}
	executableLink := filepath.Join(install, "midden-link")
	if err := os.Symlink(executable, executableLink); err == nil {
		location, err = resolveSkillLocation("", "alpha", executableLink)
		if err != nil {
			t.Fatal(err)
		}
		if location.root != installed || location.name != "midden-alpha" {
			t.Fatalf("resolved executable symlink changed installed sibling: %+v", location)
		}
	}

	if _, err := resolveSkillLocation("", "beta", executable); err == nil {
		t.Fatal("an unrelated project's bundles folder silently replaced a missing installed skill")
	}
	if err := os.WriteFile("go.mod", []byte("module github.com/kayiik/midden\n"), 0600); err != nil {
		t.Fatal(err)
	}
	location, err = resolveSkillLocation("", "beta", executable)
	if err != nil {
		t.Fatal(err)
	}
	if location.root != checkout || location.name != "beta" {
		t.Fatalf("checkout fallback did not resolve: %+v", location)
	}

	override := tempRoot()
	writeSkillFolder(t, override, "only-in-override")
	if _, err = resolveSkillLocation(override, "alpha", executable); err == nil {
		t.Fatal("explicit --skills override fell back to installed or checkout roots")
	}
	location, err = resolveSkillLocation(override, "midden-only-in-override", executable)
	if err != nil {
		t.Fatal(err)
	}
	if location.root != override || location.name != "only-in-override" {
		t.Fatalf("explicit override did not win: %+v", location)
	}
}

func TestSkillResolutionRejectsFrontmatterNamesInvalidNamesAndSymlinks(t *testing.T) {
	root := t.TempDir()
	writeSkillFolder(t, root, "random-folder")
	frontmatter := filepath.Join(root, "random-folder", "SKILL.md")
	if err := os.WriteFile(frontmatter, []byte("---\nname: midden-unrelated\ndescription: Do not guess.\n---\n# Unrelated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSkillLocation(root, "midden-unrelated", ""); err == nil {
		t.Fatal("unrelated SKILL.md frontmatter name was guessed")
	}

	for _, name := range []string{"", ".", "..", "../outside", `bad\name`, "bad/name", "C:outside", "trailing.", " trailing", "CON", "COM1.txt", "line\nbreak"} {
		t.Run(name, func(t *testing.T) {
			if err := validateSkillName(name); err == nil {
				t.Fatalf("invalid skill name accepted: %q", name)
			}
		})
	}
	for _, name := range []string{"short-form", "short form", "技能 名", "midden-skill-builder", "media_2", "lesson.v1", "-leading", "_leading", ".hidden"} {
		if err := validateSkillName(name); err != nil {
			t.Fatalf("valid skill name rejected: %q: %v", name, err)
		}
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("# Outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-folder")); err == nil {
		if _, err := resolveSkillLocation(root, "linked-folder", ""); err == nil {
			t.Fatal("symlinked skill folder was accepted")
		}
	}
	fileRoot := t.TempDir()
	writeSkillFolder(t, fileRoot, "linked-file")
	skillFile := filepath.Join(fileRoot, "linked-file", "SKILL.md")
	if err := os.Remove(skillFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "SKILL.md"), skillFile); err == nil {
		if _, err := resolveSkillLocation(fileRoot, "linked-file", ""); err == nil {
			t.Fatal("symlinked SKILL.md was accepted")
		}
	}
}

func TestCreateSkillBundleUsesResolvedAliasFolderAndManifest(t *testing.T) {
	collection := syntheticCollection(t)
	root := t.TempDir()
	writeSkillFolder(t, root, "short-form")

	result, err := CreateSkillBundle(root, "midden-short-form", collection, filepath.Join(t.TempDir(), "bundle"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(result.Path, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest SkillBundleManifest
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Skill != "short-form" {
		t.Fatalf("bundle manifest did not preserve resolved folder name: %+v", manifest)
	}
}
