package material

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReceiptTravelsWithSharedSourcesAndDetectsChangedOutputs(t *testing.T) {
	service, source, _ := fixture(t)
	view, err := service.Open(source, ReadOptions{Limit: 10, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "deliverables")
	sources := filepath.Join(project, "sources")
	if _, err := service.Collect(CollectOptions{Views: []string{view.ID}, Out: sources}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"article.md", "thread.md"} {
		artifact := filepath.Join(project, name)
		if err := os.WriteFile(artifact, []byte("A synthetic outcome. Sources: ./sources\n"), 0600); err != nil {
			t.Fatal(err)
		}
		receipt, err := CreateReceipt(artifact, sources, project)
		if err != nil {
			t.Fatal(err)
		}
		if receipt.Sources != "sources" || receipt.Artifact != name {
			t.Fatalf("portable references: %+v", receipt)
		}
		raw, _ := json.Marshal(receipt)
		if err := os.WriteFile(artifact+".receipt.json", raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	moved := project + "-moved"
	if err := os.Rename(project, moved); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"article.md", "thread.md"} {
		if report, err := VerifyReceipt(filepath.Join(moved, name+".receipt.json")); err != nil || !report.Valid {
			t.Fatalf("relocated %s: %+v, %v", name, report, err)
		}
	}
	os.WriteFile(filepath.Join(moved, "article.md"), []byte("Edited outcome"), 0600)
	if report, err := VerifyReceipt(filepath.Join(moved, "article.md.receipt.json")); err != nil || report.Valid {
		t.Fatalf("changed artifact: %+v, %v", report, err)
	}
	if report, err := VerifyReceipt(filepath.Join(moved, "thread.md.receipt.json")); err != nil || !report.Valid {
		t.Fatalf("sibling was incorrectly invalidated: %+v, %v", report, err)
	}
	file, err := os.OpenFile(filepath.Join(moved, "sources", "records.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("\n")
	file.Close()
	if report, err := VerifyReceipt(filepath.Join(moved, "thread.md.receipt.json")); err != nil || report.Valid {
		t.Fatalf("changed sources: %+v, %v", report, err)
	}
}
