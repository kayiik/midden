package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestStudioCoreContentJourneyUsesRealCoreAndPreservesVerdicts(t *testing.T) {
	app := coreApp(t)
	style := expectCore(t, app, "GET", "/api/core/style", nil, 200)
	if style["origin"] != "default" {
		t.Fatalf("style: %v", style)
	}
	expectCore(t, app, "POST", "/api/core/style/init", map[string]any{"out": "midden-style.md"}, 200)
	if style := expectCore(t, app, "GET", "/api/core/style", nil, 200); style["origin"] == "default" {
		t.Fatalf("workspace guidance was ignored: %v", style)
	}
	view := expectCore(t, app, "POST", "/api/core/views", map[string]any{"tool": "claude", "session": fixtureSession, "limit": 10}, 200)
	expectCore(t, app, "POST", "/api/core/collect", map[string]any{"views": []string{view["view_id"].(string)}, "out": "sources"}, 200)
	expectCore(t, app, "POST", "/api/core/replay", map[string]any{"collection": "sources", "out": "demo.cast"}, 200)
	if _, err := os.Stat(filepath.Join(app.paths.Files, "demo.cast.replay.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.paths.Files, "article.md"), []byte("Synthetic article. Sources: sources\n"), 0600); err != nil {
		t.Fatal(err)
	}
	expectCore(t, app, "POST", "/api/core/receipt", map[string]any{"path": "article.md", "sources": "sources", "out": "article.receipt.json"}, 200)
	if report := expectCore(t, app, "GET", "/api/core/receipt/verify?path=article.receipt.json", nil, 200); report["valid"] != true {
		t.Fatalf("receipt: %v", report)
	}
	secret := "ghp_" + "ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"
	if err := os.WriteFile(filepath.Join(app.paths.Files, "review.md"), []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	review := expectCore(t, app, "POST", "/api/core/share-safe", map[string]any{"paths": []string{"review.md"}}, 200)
	if review["needs_review"] != true {
		t.Fatalf("review verdict lost: %v", review)
	}
	usage := expectCore(t, app, "GET", "/api/core/usage-summary?days=0&repo="+url.QueryEscape("nonexistent"), nil, 200)
	if rows := list(t, usage, "rows"); len(rows) != 0 {
		t.Fatalf("usage scope widened: %v", usage)
	}
}

func TestStudioCoreNewSurfacesKeepWorkspaceBoundaries(t *testing.T) {
	app := coreApp(t)
	for route, body := range map[string]any{
		"style/init": map[string]any{"out": "../outside.md"},
		"share-safe": map[string]any{"paths": []string{"../outside.md"}},
		"receipt":    map[string]any{"path": "../outside.md", "sources": "sources", "out": "receipt.json"},
		"replay":     map[string]any{"collection": "../sources", "out": "new.cast"},
		"video/plan": map[string]any{"manifest": "video.json", "out": "request.json", "videoOut": "../outside.mp4"},
	} {
		expectCore(t, app, "POST", "/api/core/"+route, body, 400)
	}
	if err := app.validateCoreArgs([]string{"video", "render", "video.json", "--pipeline", "anything", "--out", "film.mp4"}); err == nil {
		t.Fatal("structured API accepted arbitrary executable selection")
	}
}
