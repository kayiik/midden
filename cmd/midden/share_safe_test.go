package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareSafeJSONIsAResultEvenWhenReviewIsRequired(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "draft.md")
	secret := "ghp_" + strings.Repeat("R", 36)
	os.WriteFile(path, []byte("Accidental key: "+secret), 0600)
	var out bytes.Buffer
	err := runShareSafe([]string{path, "--json"}, &out)
	if !errors.Is(err, errShareReview) {
		t.Fatalf("expected a review verdict: %v", err)
	}
	var report struct {
		NeedsReview bool `json:"needs_review"`
		Scanned     int  `json:"files_scanned"`
	}
	if json.Unmarshal(out.Bytes(), &report) != nil || !report.NeedsReview || report.Scanned != 1 || strings.Contains(out.String(), secret) {
		t.Fatalf("unsafe or invalid report: %s", out.String())
	}
	after, _ := os.ReadFile(path)
	if string(after) != "Accidental key: "+secret {
		t.Fatal("share-safe modified the draft")
	}
}

func TestShareSafeDoesNotCallUninspectedMediaClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slides.pdf")
	os.WriteFile(path, []byte("synthetic binary"), 0600)
	var out bytes.Buffer
	if err := runShareSafe([]string{path, "--json"}, &out); !errors.Is(err, errShareReview) {
		t.Fatalf("uninspected file passed: %v", err)
	}
	if !strings.Contains(out.String(), `"partial":true`) {
		t.Fatalf("inspection gap missing: %s", out.String())
	}
}
