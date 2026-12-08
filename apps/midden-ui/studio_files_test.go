package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStudioProjectAssociatesExplicitSourcesAndSnapshotKeepsIndependentBytes(t *testing.T) {
	app := coreApp(t)
	view := expectCore(t, app, "POST", "/api/core/views", map[string]any{"tool": "claude", "session": fixtureSession, "limit": 10}, 200)
	expectCore(t, app, "POST", "/api/core/collect", map[string]any{"views": []string{view["view_id"].(string)}, "out": "sources"}, 200)
	article := filepath.Join(app.paths.Files, "article.md")
	before := []byte("A recorded outcome. Sources: sources\n")
	if err := os.WriteFile(article, before, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"schema": "midden.deliverables/v1", "sources": "sources", "outputs": []map[string]any{{"path": "article.md", "kind": "article"}}}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(app.paths.Files, "deliverables.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	project := expectCore(t, app, "GET", "/api/studio/project", nil, 200)
	if len(list(t, project, "outputs")) != 1 {
		t.Fatalf("unassociated deliverable: %v", project)
	}
	other := expectCore(t, app, "GET", "/api/studio/project?repo=unrelated", nil, 200)
	if len(list(t, other, "outputs")) != 0 {
		t.Fatal("unrelated repository received this deliverable")
	}
	snapshot := expectCore(t, app, "POST", "/api/studio/snapshot", map[string]any{"path": "article.md", "sources": "sources"}, 200)
	path := snapshot["snapshot"].(string)
	if saved, err := os.ReadFile(filepath.Join(app.paths.Files, filepath.FromSlash(path))); err != nil || string(saved) != string(before) {
		t.Fatalf("saved version changed: %q, %v", saved, err)
	}
	if err := os.WriteFile(article, []byte("A revised article."), 0600); err != nil {
		t.Fatal(err)
	}
	receipt := snapshot["receipt"].(string)
	if result := expectCore(t, app, "GET", "/api/core/receipt/verify?path="+receipt, nil, 200); result["valid"] != true {
		t.Fatalf("editing working copy invalidated saved version: %v", result)
	}
	expectCore(t, app, "POST", "/api/studio/snapshot", map[string]any{"path": "../outside.md"}, 400)
}
