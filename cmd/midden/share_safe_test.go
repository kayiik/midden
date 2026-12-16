package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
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

func TestShareSafePagesImageFindingsWithinInlineBound(t *testing.T) {
	path := filepath.Join(t.TempDir(), strings.Repeat("summary-", 12)+"slides.html")
	if err := os.WriteFile(path, []byte(strings.Repeat(`<img src="data:image/png;base64,c3ludGhldGljIQ==">`+"\n", 50)), 0600); err != nil {
		t.Fatal(err)
	}
	for offset := 0; offset < 50; {
		var out bytes.Buffer
		err := runShareSafe([]string{path, "--json", "--limit", "40", "--offset", strconv.Itoa(offset)}, &out)
		if !errors.Is(err, errShareReview) || out.Len() > 16<<10 {
			t.Fatalf("missing or oversized review page: %d bytes, %v", out.Len(), err)
		}
		var page struct {
			Findings []struct{ Line int }
			Next     int `json:"next_offset"`
		}
		if json.Unmarshal(out.Bytes(), &page) != nil || len(page.Findings) == 0 || page.Findings[0].Line != offset+1 {
			t.Fatalf("unexpected first finding at offset %d", offset)
		}
		offset += len(page.Findings)
		if offset < 50 && page.Next != offset || offset == 50 && page.Next != 0 {
			t.Fatalf("incorrect next offset %d at %d", page.Next, offset)
		}
	}
}

func TestShareSafeEmbeddedImagesRequireTheirOwnReview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "slides.html")
	policy := filepath.Join(root, "policy.json")
	const image = `<img src="data:image/png;base64,c3ludGhldGljLWltYWdlIQ==">`
	scan := func(html, rules string, review bool) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(html), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(policy, []byte(rules), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := runShareSafe([]string{path, "--policy", policy, "--json"}, &out)
		if review && !errors.Is(err, errShareReview) || !review && err != nil {
			t.Fatalf("unexpected share verdict: %v %s", err, out.String())
		}
		return out.String()
	}
	raw := scan(image, `{}`, true)
	var result struct {
		Findings []struct {
			Category string `json:"category"`
			Digest   string `json:"image_uri_sha256"`
		} `json:"findings"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil || len(result.Findings) != 1 || result.Findings[0].Category != "embedded_media" ||
		len(result.Findings[0].Digest) != 64 || strings.Contains(raw, "c3ludGhl") || strings.Contains(raw, "credential") {
		t.Fatalf("an embedded image must be reported as media, without its content: %s", raw)
	}
	rules := `{"reviewed_image_uri_sha256":["` + result.Findings[0].Digest + `"]}`
	scan(image, rules, false)
	scan(strings.Replace(image, "IQ==", "Ig==", 1), rules, true)
	if raw := scan(strings.Repeat(image, 201), rules, true); !strings.Contains(raw, `"partial":true`) {
		t.Fatalf("reviewed images hid a scan limit: %s", raw)
	}
	if raw := scan(image+" ghp_"+strings.Repeat("R", 36), rules, true); !strings.Contains(raw, `"category":"credential"`) {
		t.Fatalf("image review suppressed a real credential finding: %s", raw)
	}
}
