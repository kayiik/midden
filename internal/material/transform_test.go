package material

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionSelectionMergeAndExportPreserveEvidence(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{Limit: 12, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	full := filepath.Join(root, "full")
	if _, err = service.Collect(CollectOptions{Views: []string{view.ID}, Out: full}); err != nil {
		t.Fatal(err)
	}
	chosen := filepath.Join(root, "chosen")
	if _, err = Select(full, []string{view.Records[11].ID}, chosen); err != nil {
		t.Fatal(err)
	}
	merged := filepath.Join(root, "merged")
	result, err := Merge([]string{full, chosen}, merged)
	if err != nil {
		t.Fatal(err)
	}
	if result.RecordCount != 12 {
		t.Fatal("merge duplicated shared evidence")
	}
	out := filepath.Join(root, "source-notes.md")
	if err = Export(merged, out, "markdown"); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "scheduler issue is still unresolved") {
		t.Fatal("export lost the scoped outcome")
	}
	if err = Export(merged, out, "markdown"); err == nil {
		t.Fatal("export overwrote an existing file")
	}
	if _, err = Select(full, []string{"not-a-record"}, filepath.Join(root, "bad")); err == nil {
		t.Fatal("unknown selection silently shrank")
	}
}

func TestMergeDoesNotRestoreOmittedWorkspaceOrIgnoreConflictingBoundaries(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "collection")
	if _, err = service.Collect(CollectOptions{Views: []string{view.ID}, Out: path}); err != nil {
		t.Fatal(err)
	}
	rows, manifest, err := ReadCollectionWithManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	local := manifest.Sources[0]
	local.Workspace = "recorded-workspace"
	portable := local
	portable.Workspace = ""
	for _, versions := range [][]CollectionSource{{local, portable}, {portable, local}} {
		_, sources, err := canonicalRecords(rows, versions)
		if err != nil || len(sources) != 1 || sources[0].Workspace != "" {
			t.Errorf("inconsistent private path: %+v, %v", sources, err)
		}
	}
	portable.Boundary.Records++
	if _, _, err = canonicalRecords(rows, []CollectionSource{local, portable}); err == nil {
		t.Fatal("conflicting source boundaries were merged")
	}
}

func TestMergeCopilotLegacyAttributionKeepsTheMoreSpecificRole(t *testing.T) {
	source := Source{Tool: "copilot", ID: "recorded"}
	digest := "sha256:" + strings.Repeat("a", 64)
	origins := []CollectionSource{{Source: source, Digest: digest}}
	for _, tc := range []struct{ kind, old, current string }{
		{"session.task_complete", "", "assistant"},
		{"session.task_complete", "", "subagent:assistant"},
		{"user.message", "user", "subagent:user"},
		{"assistant.message", "assistant", "subagent:assistant"},
	} {
		legacy := Record{Source: source, ID: "copilot:recorded:0@0-5", Kind: tc.kind, Role: tc.old,
			Text: "hello", Reference: Reference{SourceDigest: digest, ViewID: "earlier"}}
		current := legacy
		current.Role, current.Reference.ViewID = tc.current, "newer"
		for _, pair := range [][]Record{{legacy, current}, {current, legacy}} {
			rows, _, err := canonicalRecords(pair, origins)
			if err != nil || len(rows) != 1 || rows[0] != current {
				t.Errorf("%s: lost the more specific attribution: %+v (%v)", tc.kind, rows, err)
			}
		}
		wrongRole, wrongText := current, current
		wrongRole.Role, wrongText.Text = "other", "altered"
		for _, bad := range []Record{wrongRole, wrongText} {
			if _, _, err := canonicalRecords([]Record{legacy, bad}, origins); err == nil {
				t.Fatal("conflicting records merged", bad)
			}
		}
	}
}

func TestCollectionVerificationFindsTampering(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "collection")
	if _, err = service.Collect(CollectOptions{Views: []string{view.ID}, Out: path}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "records.jsonl")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "Recorded", "Altered!", 1))
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := Verify(path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid || len(report.Problems) == 0 {
		t.Fatal("tampered data was verified")
	}
	if _, err = Select(path, []string{view.Records[0].ID}, filepath.Join(t.TempDir(), "copied")); err == nil {
		t.Fatal("transform accepted invalid source collection")
	}
}

func TestCollectionExportsOfflineHTMLReceipt(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{Limit: 12, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(t.TempDir(), "sources")
	if _, err = service.Collect(CollectOptions{Views: []string{view.ID}, Out: full}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "receipt.html")
	if err = Export(full, out, "html"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if !strings.Contains(body, "<!doctype html>") ||
		!strings.Contains(body, "Midden verified source receipt") ||
		!strings.Contains(body, "scheduler issue is still unresolved") {
		t.Fatalf("offline HTML receipt lost evidence: %s", body[:min(len(body), 500)])
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "src=\"http") {
		t.Fatal("HTML receipt is not a network-free static document")
	}
}

func TestCollectionMigrationKeepsV1AndRefusesUnknownSchema(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{Limit: 12, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sources")
	if _, err = service.Collect(CollectOptions{Views: []string{view.ID}, Out: path}); err != nil {
		t.Fatal(err)
	}
	migrated := filepath.Join(t.TempDir(), "migrated")
	result, err := Migrate(path, migrated)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourceSchema != CollectionSchema || result.TargetSchema != CollectionSchema || result.Action != "copied-and-reverified" {
		t.Fatalf("v1 migration result wrong: %+v", result)
	}
	report, err := Verify(migrated)
	if err != nil || !report.Valid {
		t.Fatalf("migrated collection invalid: %+v, %v", report, err)
	}

	raw, err := os.ReadFile(filepath.Join(path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), CollectionSchema, "midden.collection/v999", 1))
	if err = os.WriteFile(filepath.Join(path, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Migrate(path, filepath.Join(t.TempDir(), "refused")); err == nil || !strings.Contains(err.Error(), "unsupported source schema") {
		t.Fatalf("unknown collection schema was not refused: %v", err)
	}
}

func TestGenuineV004CollectionReadsVerifiesAndMigrates(t *testing.T) {
	fixturePath := filepath.Join("testdata", "v0.0.4-collection")
	report, err := Verify(fixturePath)
	if err != nil || !report.Valid {
		t.Fatalf("genuine v0.0.4 collection fixture failed verification: %+v, %v", report, err)
	}
	records, manifest, err := ReadCollectionWithManifest(fixturePath)
	if err != nil {
		t.Fatalf("failed to read genuine v0.0.4 collection: %v", err)
	}
	if manifest.Schema != CollectionSchema || len(records) != 2 {
		t.Fatalf("unexpected v0.0.4 collection contents: schema=%q records=%d", manifest.Schema, len(records))
	}
	migrated := filepath.Join(t.TempDir(), "migrated-v004")
	res, err := Migrate(fixturePath, migrated)
	if err != nil {
		t.Fatalf("migrating genuine v0.0.4 collection failed: %v", err)
	}
	if res.SourceSchema != CollectionSchema || res.TargetSchema != CollectionSchema || res.Action != "copied-and-reverified" {
		t.Fatalf("unexpected migration result for v0.0.4 fixture: %+v", res)
	}
	migratedReport, err := Verify(migrated)
	if err != nil || !migratedReport.Valid {
		t.Fatalf("migrated v0.0.4 collection failed verification: %+v, %v", migratedReport, err)
	}
}
