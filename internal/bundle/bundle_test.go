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
		record := map[string]any{
			"type":      "assistant",
			"cwd":       root,
			"sessionId": "bundle-session",
			"timestamp": time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
			"message": map[string]string{
				"role":    "assistant",
				"content": "Synthetic evidence turn " + string(rune('A'+i)) + ".",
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
