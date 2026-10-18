package sharesafe

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSharingScanReportsLocationsAndFixesWithoutRepeatingValues(t *testing.T) {
	secret := "ghp_" + strings.Repeat("Z", 36)
	text := "Intro\n" + secret + "\nContact writer@private.test and https://studio.internal/path\nC:\\Users\\private-user\\notes.md\nExample Client work\n"
	findings := Scan(text, Policy{PrivateNames: []string{"Example Client"}})
	kinds := map[string]bool{}
	for _, finding := range findings {
		kinds[finding.Category] = true
		if finding.Line < 2 || finding.Column < 1 || finding.Fix == "" {
			t.Fatalf("invalid location: %+v", finding)
		}
	}
	for _, kind := range []string{"credential", "email", "hostname", "private_path", "configured_name"} {
		if !kinds[kind] {
			t.Errorf("missing category %s: %+v", kind, findings)
		}
	}
	raw, _ := json.Marshal(findings)
	for _, value := range []string{secret, "writer@private.test", "studio.internal", "private-user", "Example Client"} {
		if strings.Contains(string(raw), value) {
			t.Errorf("finding leaked %q", value)
		}
	}
	if findings[0].Line != 2 || findings[0].Column != 1 {
		t.Fatalf("first finding: %+v", findings[0])
	}
}

func TestSharingAllowListsNeverDisableCredentialDetection(t *testing.T) {
	secret := "ghp_" + strings.Repeat("Q", 36)
	text := "https://public.test writer@public.test " + secret
	findings := Scan(text, Policy{AllowedHosts: []string{"public.test"}, AllowedEmails: []string{"writer@public.test"}})
	if len(findings) != 1 || findings[0].Category != "credential" {
		t.Fatalf("allow lists: %+v", findings)
	}
	if findings := Scan("Read https://example.com/docs and contact person@example.org. Version 1.26.9; ./docs/readme.md", Policy{}); len(findings) != 0 {
		t.Fatalf("harmless examples: %+v", findings)
	}
}

func TestSharingScanIsBoundedAndHandlesUnicodeColumns(t *testing.T) {
	findings := Scan("éé writer@private.test", Policy{})
	if len(findings) != 1 || findings[0].Column != 4 {
		t.Fatalf("unicode position: %+v", findings)
	}
	if findings := Scan(strings.Repeat("writer@private.test\n", 10000), Policy{}); len(findings) != MaxFindings {
		t.Fatalf("finding budget: %d", len(findings))
	}
}
