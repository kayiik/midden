package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// Fixtures are synthetic. Real secrets must never enter a test file.
func TestRedactsCommonSecretShapes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		gone string
		rule string
	}{
		{"github classic", "token is ghp_" + strings.Repeat("a", 36) + " ok", "ghp_", "github_token"},
		{"github fine grained", "github_pat_" + strings.Repeat("b", 30), "github_pat_", "github_fine_grained"},
		{"aws access key", "key AKIAIOSFODNN7EXAMPLE here", "AKIAIOSFODNN7EXAMPLE", "aws_access_key"},
		{"slack", "xoxb-123456789012-abcdefghijkl", "xoxb-", "slack_token"},
		{"google", "AIza" + strings.Repeat("c", 35), "AIza", "google_api_key"},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk", "eyJhbGci", "jwt"},
		{"assigned secret", `API_KEY="s3cr3tvalue12345"`, "s3cr3tvalue12345", "assigned_secret"},
		{"bearer", "Authorization: Bearer abcdefghij1234567890", "abcdefghij1234567890", "bearer_token"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Text(tc.in)
			if !got.Redacted {
				t.Fatalf("secret not detected in %q", tc.in)
			}
			if strings.Contains(got.Text, tc.gone) {
				t.Errorf("secret survived redaction: %q", got.Text)
			}
			found := false
			for _, f := range got.Findings {
				if f.Rule == tc.rule {
					found = true
				}
			}
			if !found {
				t.Errorf("expected rule %q, got %v", tc.rule, got.Findings)
			}
		})
	}
}

func TestRedactsPrivateKeyBlocks(t *testing.T) {
	in := "before\n-----BEGIN RSA PRIVATE KEY-----\nMIIEabcdef\nghijkl\n-----END RSA PRIVATE KEY-----\nafter"
	got := Text(in)

	if strings.Contains(got.Text, "MIIEabcdef") {
		t.Error("private key body survived redaction")
	}
	if !strings.Contains(got.Text, "before") || !strings.Contains(got.Text, "after") {
		t.Error("redaction destroyed surrounding context")
	}
}

func TestRedactsConnectionStringPasswordOnly(t *testing.T) {
	// The host and user are useful context for a tutorial; only the password
	// must go.
	got := Text("postgres://appuser:hunter2secret@db.internal:5432/mydb")

	if strings.Contains(got.Text, "hunter2secret") {
		t.Errorf("password survived: %q", got.Text)
	}
	if !strings.Contains(got.Text, "db.internal") {
		t.Errorf("host should be preserved: %q", got.Text)
	}
	if !strings.Contains(got.Text, "appuser") {
		t.Errorf("username should be preserved: %q", got.Text)
	}
}

func TestRedactsAWSAccountIDInARN(t *testing.T) {
	got := Text("arn:aws:iam::123456789012:role/MyRole")
	if strings.Contains(got.Text, "123456789012") {
		t.Errorf("account id survived: %q", got.Text)
	}
	if !strings.Contains(got.Text, "role/MyRole") {
		t.Errorf("resource path should be preserved: %q", got.Text)
	}
}

func TestPlaceholdersAreActionable(t *testing.T) {
	// "[REDACTED]" produces an unusable tutorial. A placeholder should tell
	// the reader what is missing and how to get it.
	got := Text("export GITHUB_TOKEN=ghp_" + strings.Repeat("z", 36))
	if !strings.Contains(got.Text, "ask operator") {
		t.Errorf("placeholder should be actionable, got %q", got.Text)
	}
}

func TestCleanTextIsUnchanged(t *testing.T) {
	// False positives are costly: they corrupt otherwise-good content.
	clean := []string{
		"Run go build -o midden ./cmd/midden and then ./midden doctor",
		"The session was 681 MiB and failed to resume after 18 seconds.",
		"See https://github.com/kayiik/midden for the source.",
		"func Classify(kind string) Class { return Signal }",
	}
	for _, in := range clean {
		got := Text(in)
		if got.Redacted {
			t.Errorf("false positive on %q: %v", in, got.Findings)
		}
		if got.Text != in {
			t.Errorf("clean text modified:\n got %q\nwant %q", got.Text, in)
		}
	}
}

func TestRedactionIsIdempotent(t *testing.T) {
	// Nuggets are redacted at extraction and again on the way into the store.
	// A second pass must not nest placeholders.
	once := Text("token: ghp_" + strings.Repeat("q", 36))
	twice := Text(once.Text)

	if twice.Text != once.Text {
		t.Errorf("second pass changed the text:\n once %q\ntwice %q", once.Text, twice.Text)
	}
}

func TestAssignedSecretPlaceholders(t *testing.T) {
	for _, in := range []string{
		"token: <token>", "export API_KEY=<key>", "password: <Pass>", "Try token: <token>.",
		"Set `API_KEY=<YOUR_API_KEY>` in .env", "`token: <TOKEN>`", "**password: <PASSWORD>**.",
		"[token=<TOKEN>]", "{token=<TOKEN>}",
		"token: <API_KEY — ask operator>", "token=<SECRET - ask operator>",
	} {
		if got := Text(in); got.Text != in || got.Redacted || len(got.Findings) != 0 {
			t.Errorf("changed placeholder %q: %+v", in, got)
		}
		if found := Locations(in); len(found) != 0 {
			t.Errorf("reported placeholder %q: %+v", in, found)
		}
	}
	for _, in := range []string{"token=<abc>def12345", "token=<ABC>def12345", "token=<ABC>`def12345", "password=password"} {
		key, _, _ := strings.Cut(in, "=")
		if got := Text(in); !got.Redacted || got.Text != key+"=<SECRET — ask operator>" {
			t.Errorf("assignment not fully filtered: %+v", got)
		}
		if found := Locations(in); len(found) != 1 || found[0].Start != len(key)+1 || found[0].End != len(in) {
			t.Errorf("wrong assignment span: %+v", found)
		}
	}
}

func TestSummaryNeverEchoesTheSecret(t *testing.T) {
	secret := "ghp_" + strings.Repeat("w", 36)
	got := Text("key " + secret)
	s := Summary(got.Findings)

	if strings.Contains(s, secret) {
		t.Fatal("summary leaked the secret it was reporting")
	}
	if !strings.Contains(s, "github_token") {
		t.Errorf("summary should name the rule, got %q", s)
	}
}

func TestScanDoesNotModify(t *testing.T) {
	in := "AKIAIOSFODNN7EXAMPLE"
	fs := Scan(in)
	if len(fs) == 0 {
		t.Error("scan should report findings")
	}
	if in != "AKIAIOSFODNN7EXAMPLE" {
		t.Error("scan must not mutate its input")
	}
}

func TestNestedJSONKeysAndJSONLLinesAreRedacted(t *testing.T) {
	raw := `{"provider":{"nested":{"api_key":"nested-secret-value"}},"password":"top-secret-value","safe":"visible"}`
	got := Text(raw)
	if !got.Redacted {
		t.Fatal("nested JSON secret was not detected")
	}
	if strings.Contains(got.Text, "nested-secret-value") || strings.Contains(got.Text, "top-secret-value") {
		t.Fatalf("nested JSON secret survived: %s", got.Text)
	}
	if !strings.Contains(got.Text, "visible") {
		t.Fatal("nested JSON redaction removed safe context")
	}

	jsonl := JSONL([]byte("{\"token\":\"line-one-secret\"}\n{\"safe\":\"line-two\"}\n"))
	if !jsonl.Redacted || strings.Contains(jsonl.Text, "line-one-secret") {
		t.Fatalf("JSONL redaction failed: %+v", jsonl)
	}
}

func TestNestedMetadataIsNotACredential(t *testing.T) {
	raw := `{ "usage": {"input_tokens":5,"output_tokens":3,"max_tokens":100,"token_count":8,"input_tokens_details":{"cached_tokens":2}}, "author":"Jane", "authority":"local", "oauth_provider":"test", "auth_method":"device", "tokenizer":"example", "secretary":"Sam", "tokens":{"input":4,"output":2}, "max_token":32, "auth_required":false, "secret_name":"DEPLOY_LABEL" }`
	if got := Text(raw); got.Redacted || len(got.Findings) != 0 || got.Text != raw {
		t.Errorf("ordinary metadata was changed: %+v", got)
	}
	for _, key := range []string{
		"auth", "authorization", "accessToken", "refresh_token", "client-secret", "X-API-Key", "privateKey",
		"dbPassword", "password2", "credentials", "tokens", "passwords", "private_keys", "API_KEYS", "apiKeys",
		"TS_AUTHKEY", "TAILSCALE_AUTHKEY", "authkey", "authcode", "SECRETKEY", "secretaccesskey", "JWT_SECRETKEY", "passwordhash",
		"BASICAUTH", "PROXYAUTH", "AUTHHEADER", "TOKENVALUE",
	} {
		raw := `[{"` + key + `":"sensitive","author":"Jane"}]`
		got := Text(raw)
		if !got.Redacted || strings.Contains(got.Text, "sensitive") || !strings.Contains(got.Text, "Jane") {
			t.Errorf("%s: expected only the credential to be filtered: %+v", key, got)
		}
	}
	if got := Text(`{"author":"ghp_` + strings.Repeat("Z", 36) + `"}`); !got.Redacted || strings.Contains(got.Text, "ghp_") {
		t.Error("ordinary keys must still have their values filtered")
	}
	for _, raw := range []string{`{"tokens":{"prod":"sensitive"}}`, `{"auth_required":"sensitive"}`, `{"max_token":"sensitive"}`} {
		if got := Text(raw); !got.Redacted || strings.Contains(got.Text, "sensitive") {
			t.Errorf("unexpected value must not be treated as metadata: %+v", got)
		}
	}
}

func TestStructuralRedactionPreservesEvidenceAndFiltersKeysOnce(t *testing.T) {
	key := "ghp_" + strings.Repeat("Q", 36)
	const untouched = `"cmd": "a && <b>", "id":9007199254740993, "note":"one", "note":"two"`
	raw := " \n{ " + untouched + `, "` + key + `":1, "auth":[{"x":"sensitive"}], "details":{"message":"` + key + `"}} ` + "\n"
	got := Text(raw)
	if !json.Valid([]byte(got.Text)) || !strings.HasPrefix(got.Text, " \n{ "+untouched) || !strings.HasSuffix(got.Text, "}} \n") ||
		strings.Contains(got.Text, key) || strings.Contains(got.Text, "sensitive") || !strings.Contains(got.Text, `"<SECRET - ask operator>"`) {
		t.Errorf("filtered JSON lost evidence or leaked a value: %s", got.Text)
	}
	if !got.Redacted || len(got.Findings) != 2 || got.Findings[0] != (Finding{"github_token", 2}) || got.Findings[1] != (Finding{"nested_secret", 1}) {
		t.Errorf("expected each match exactly once: %+v", got.Findings)
	}
	if again := Text(got.Text); again.Redacted || again.Text != got.Text || len(again.Findings) != 0 {
		t.Errorf("repeated filtering changed a cleaned record: %+v", again)
	}
}

func TestStructuralRedactionHandlesEscapesAndRepeatedFields(t *testing.T) {
	raw := `[{"pa\u0073sword":"first", "password":"second", "value":"\u0067hp_` + strings.Repeat("x", 25) + `"}, {"password":"\u003cSECRET - ask operator\u003e"}]`
	got := Text(raw)
	if !json.Valid([]byte(got.Text)) || strings.Contains(got.Text, "first") || strings.Contains(got.Text, "second") || strings.Contains(got.Text, "xxxx") ||
		strings.Count(got.Text, "<SECRET - ask operator>") != 2 || !strings.Contains(got.Text, `"\u003cSECRET - ask operator\u003e"`) {
		t.Fatalf("escaped or duplicate JSON fields were mishandled: %s", got.Text)
	}
}

func TestStructuralRedactionPreservesOuterWhitespaceAndCountsInlineMatchesOnce(t *testing.T) {
	raw := "\u00a0" + `{"password":"sensitive","body":"token: ghp_` + strings.Repeat("a", 32) + `"}` + "\u00a0"
	got := Text(raw)
	if strings.Contains(got.Text, "sensitive") || !strings.HasPrefix(got.Text, "\u00a0{") || !strings.HasSuffix(got.Text, "}\u00a0") ||
		len(got.Findings) != 2 || got.Findings[0] != (Finding{"github_token", 1}) || got.Findings[1] != (Finding{"nested_secret", 1}) {
		t.Fatalf("expected one mask per value and unchanged outer whitespace: %+v", got)
	}
	if twice := Text(got.Text); twice.Redacted || twice.Text != got.Text {
		t.Fatalf("repeated redaction changed the cleaned record: %+v", twice)
	}
}

func TestImageDataURIAndImageMagicAreRedacted(t *testing.T) {
	got := Text("preview=data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAE")
	if !got.Redacted || strings.Contains(got.Text, "iVBOR") {
		t.Fatalf("image data URI survived: %s", got.Text)
	}
	raw := []byte("\x89PNG\r\n\x1a\nsynthetic-image-data")
	redacted, finding, changed := RedactImageBytes(raw)
	if !changed || finding.Rule != "image_magic" {
		t.Fatal("image magic was not detected")
	}
	if string(redacted) == string(raw) || !strings.Contains(string(redacted), "IMAGE_BINARY") {
		t.Fatalf("image bytes were not structurally replaced: %q", redacted)
	}
}
