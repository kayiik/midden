package contextpack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/material"
)

const usageRecord = `{"usage":{"input_tokens":5},"author":"Jane"}`

func contextFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "claude")
	project := filepath.Join(store, "projects", "synthetic")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "context-session.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encoder := json.NewEncoder(file)
	for i := 0; i < 12; i++ {
		text := "Synthetic context record " + strings.Repeat("evidence ", 20)
		if i == 0 {
			text = `Synthetic secret api_key="s3cr3tvalue123"`
		} else if i == 1 {
			text = usageRecord
		} else if i == 2 {
			text = `{"TS_AUTHKEY":"synthetic-value"}`
		}
		record := map[string]any{
			"type":      "assistant",
			"cwd":       root,
			"sessionId": "context-session",
			"message":   map[string]string{"role": "assistant", "content": text},
		}
		if err = encoder.Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	service := material.Service{State: filepath.Join(root, "midden"), Roots: adapter.Roots{Claude: store, Strict: true}}
	view, err := service.Open(material.Source{Tool: core.ToolClaude, ID: "context-session"}, material.ReadOptions{Limit: 12, Chars: 800})
	if err != nil {
		t.Fatal(err)
	}
	collection := filepath.Join(root, "sources")
	if _, err = service.Collect(material.CollectOptions{Views: []string{view.ID}, Out: collection}); err != nil {
		t.Fatal(err)
	}
	return collection
}

func TestContextPackPreservesSourceRedactionFlags(t *testing.T) {
	collection := contextFixture(t)
	for _, tier := range []string{"team", "public"} {
		pack, err := Create(collection, filepath.Join(t.TempDir(), "pack.json"), tier, 4096)
		if err != nil {
			t.Fatal(err)
		}
		flagged := 0
		for _, rec := range pack.Records {
			if rec.Redacted {
				flagged++
			}
		}
		if flagged != 2 || len(pack.Records) != 12 {
			t.Errorf("%s: expected the two filtered records to keep their flags, got %d", tier, flagged)
		}
	}
}

func TestContextPackBudgetPrivacyAndEvalDelta(t *testing.T) {
	collection := contextFixture(t)
	manifest, err := Create(collection, filepath.Join(t.TempDir(), "pack.json"), "private", 80)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.RecordsSelected == 0 || manifest.EstimatedTokens > manifest.TokenBudget {
		t.Fatalf("context pack exceeded budget or selected nothing: %+v", manifest)
	}
	full := int64(manifest.RecordsExcluded+manifest.RecordsSelected) * 50
	delta := MeasureEval(full, manifest.EstimatedTokens)
	if !delta.Measurable || delta.SavedTokens <= 0 {
		t.Fatalf("context pack eval had no measurable delta: %+v", delta)
	}
	keptUsage := false
	for _, rec := range manifest.Records {
		if rec.Text == usageRecord && !rec.Redacted {
			keptUsage = true
		}
		prefix := rec.SourceTool + ":" + rec.SourceSession + ":"
		if strings.HasPrefix(rec.ID, prefix+prefix) {
			t.Fatalf("context pack record id doubled tool:session prefix: %s", rec.ID)
		}
	}
	if manifest.PrivacyExcluded != 2 || !keptUsage {
		t.Fatalf("private pack must exclude both credentials but keep ordinary usage evidence: %+v", manifest)
	}
}
