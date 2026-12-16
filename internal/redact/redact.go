// Package redact removes secrets before they can be stored.
//
// Redaction happens at EXTRACTION, not at publication. Nuggets are written to
// a store that may be synced, backed up, or committed to a repository, so a
// secret that reaches the store has already escaped. By the time a human is
// deciding whether to publish, it is too late.
//
// Placeholders are actionable rather than opaque: an artifact that says
// "<AWS_ACCOUNT_ID — ask operator>" is still a usable tutorial, whereas one
// full of "[REDACTED]" is not.
package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Rule is one secret pattern and what to put in its place.
type Rule struct {
	Name        string
	Pattern     *regexp.Regexp
	Placeholder string
	// Group is the capture group to replace; 0 replaces the whole match.
	Group int
}

// Finding records one redaction, for reporting without echoing the secret.
type Finding struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}

// Location identifies a credential candidate without retaining its value.
// Offsets refer to the original text, before any replacement.
type Location struct {
	Rule        string `json:"rule"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Placeholder string `json:"placeholder"`
}

func (rule Rule) span(text string, match []int) (int, int, bool) {
	group := rule.Group * 2
	if group+1 >= len(match) || match[group] < 0 {
		return 0, 0, false
	}
	start, end := match[group], match[group+1]
	return start, end, start < end && !valuePlaceholder.MatchString(text[start:end])
}

func Locations(text string) []Location {
	result := []Location{}
	for _, rule := range rules {
		for _, match := range rule.Pattern.FindAllStringSubmatchIndex(text, 200) {
			if len(result) >= 200 {
				return result
			}
			start, end, ok := rule.span(text, match)
			if !ok {
				continue
			}
			overlaps := false
			for _, previous := range result {
				if start < previous.End && end > previous.Start {
					overlaps = true
					break
				}
			}
			if !overlaps {
				result = append(result, Location{rule.Name, start, end, rule.Placeholder})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Start < result[j].Start })
	return result
}

// Result is the outcome of redacting a text.
type Result struct {
	Text     string    `json:"text"`
	Findings []Finding `json:"findings,omitempty"`
	Redacted bool      `json:"redacted"`
}

const operatorPlaceholder = `<[A-Z_]+ [-—] ask operator>`
const placeholder = `<[A-Z_]+>|` + operatorPlaceholder
const nestedPlaceholder = "<SECRET - ask operator>"

var placeholderPattern = regexp.MustCompile(placeholder)

// Markdown delimiters and punctuation can push <token> past the assignment
// threshold. Exempt only a whole placeholder, not a prefix of a longer value.
var valuePlaceholder = regexp.MustCompile(`^(?:` + placeholder + `|<[A-Za-z_]{1,5}>)[\x60*\]}]*[.!?]?$`)

// rules are ordered most-specific first: a GitHub token should be recognised
// as a GitHub token before a generic high-entropy match claims it.
var rules = []Rule{
	{
		Name:        "image_data_uri",
		Pattern:     regexp.MustCompile(`(?i)\bdata:image/[a-z0-9.+-]+;base64,[A-Za-z0-9+/]+(?:[\r\n]+[A-Za-z0-9+/]+)*={0,2}`),
		Placeholder: "<IMAGE_BINARY - ask operator>",
	},
	{
		Name:        "github_token",
		Pattern:     regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{16,255})\b`),
		Placeholder: "<GITHUB_TOKEN — ask operator>",
	},
	{
		Name:        "github_fine_grained",
		Pattern:     regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,255}\b`),
		Placeholder: "<GITHUB_TOKEN — ask operator>",
	},
	{
		Name:        "aws_access_key",
		Pattern:     regexp.MustCompile(`\b((?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16})\b`),
		Placeholder: "<AWS_ACCESS_KEY_ID — ask operator>",
	},
	{
		Name:        "aws_account_id",
		Pattern:     regexp.MustCompile(`\barn:aws[a-z-]*:[a-z0-9-]+:[a-z0-9-]*:(\d{12}):`),
		Placeholder: "<AWS_ACCOUNT_ID>",
		Group:       1,
	},
	{
		Name:        "slack_token",
		Pattern:     regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
		Placeholder: "<SLACK_TOKEN — ask operator>",
	},
	{
		Name:        "openai_key",
		Pattern:     regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
		Placeholder: "<API_KEY — ask operator>",
	},
	{
		Name:        "anthropic_key",
		Pattern:     regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`),
		Placeholder: "<API_KEY — ask operator>",
	},
	{
		Name:        "google_api_key",
		Pattern:     regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		Placeholder: "<GOOGLE_API_KEY — ask operator>",
	},
	{
		Name:        "private_key_block",
		Pattern:     regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`),
		Placeholder: "<PRIVATE_KEY — ask operator>",
	},
	{
		Name:        "jwt",
		Pattern:     regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
		Placeholder: "<JWT — ask operator>",
	},
	{
		Name:        "connection_string_password",
		Pattern:     regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+):([^\s@]{3,})@`),
		Placeholder: "<PASSWORD>",
		Group:       2,
	},
	{
		// Match complete placeholders before the generic value, which stops at spaces.
		Name:        "assigned_secret",
		Pattern:     regexp.MustCompile(`(?i:\b(?:api[_-]?key|secret|password|passwd|token|credential|auth)[a-z_]*)\s*[:=]\s*["']?(` + operatorPlaceholder + `|[^\s"',;)]{8,})["']?`),
		Placeholder: "<SECRET — ask operator>",
		Group:       1,
	},
	{
		Name:        "bearer_token",
		Pattern:     regexp.MustCompile(`(?i)\b(?:bearer|authorization:\s*bearer)\s+([A-Za-z0-9._~+/=-]{16,})`),
		Placeholder: "<BEARER_TOKEN — ask operator>",
		Group:       1,
	},
	{
		Name:        "hetzner_or_cloudflare_token",
		Pattern:     regexp.MustCompile(`(?i)\b(?:hcloud|cloudflare|cf)[_-]?(?:api[_-]?)?token\s*[:=]\s*["']?([A-Za-z0-9_-]{20,})["']?`),
		Placeholder: "<API_TOKEN — ask operator>",
		Group:       1,
	},
}

// Text redacts secrets from a string.
func Text(s string) Result {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid([]byte(trimmed)) {
		return text(s)
	}
	result := jsonText(trimmed)
	if len(s) != len(trimmed) {
		result.Text = strings.Replace(s, trimmed, result.Text, 1)
	}
	return result
}

func jsonText(s string) Result {
	// Splice only changed tokens into the original JSON. Re-encoding a map
	// would discard duplicate fields, change quoting and lose exact evidence.
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var out strings.Builder
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	counts := map[string]int{}
	copied := 0
	replace := func(start int, replacement string) {
		out.WriteString(s[copied:start])
		encoded.Reset()
		_ = encoder.Encode(replacement)
		out.Write(bytes.TrimSuffix(encoded.Bytes(), []byte("\n")))
		copied = int(dec.InputOffset())
	}
	// The complete document is validated above. Filter decoded strings,
	// including object keys, once even when the source contains escapes.
	token := func() json.Token {
		start := int(dec.InputOffset())
		tok, _ := dec.Token()
		if str, ok := tok.(string); ok {
			if clean := text(str); clean.Redacted {
				replace(start+strings.IndexByte(s[start:], '"'), clean.Text)
				mergeFindings(counts, clean.Findings)
			}
		}
		return tok
	}
	var visit func()
	visit = func() {
		open, container := token().(json.Delim)
		if !container {
			return
		}
		for dec.More() {
			if open == '{' {
				key := token().(string)
				value := strings.TrimLeft(s[dec.InputOffset():], ": \r\n\t")
				if nestedKey(key, value) {
					var raw json.RawMessage
					_ = dec.Decode(&raw)
					var previous string
					if raw[0] == '"' && json.Unmarshal(raw, &previous) == nil && previous == nestedPlaceholder {
						continue
					}
					replace(int(dec.InputOffset())-len(raw), nestedPlaceholder)
					counts["nested_secret"]++
					continue
				}
			}
			visit()
		}
		_, _ = dec.Token()
	}
	visit()
	if copied == 0 {
		return Result{Text: s}
	}
	out.WriteString(s[copied:])
	return resultWithCounts(out.String(), counts)
}

func text(s string) Result {
	counts := map[string]int{}

	for _, rule := range rules {
		rule := rule
		s = rule.Pattern.ReplaceAllStringFunc(s, func(match string) string {
			if rule.Group == 0 {
				counts[rule.Name]++
				return rule.Placeholder
			}

			start, end, ok := rule.span(match, rule.Pattern.FindStringSubmatchIndex(match))
			if !ok {
				return match
			}
			counts[rule.Name]++
			return match[:start] + rule.Placeholder + match[end:]
		})
	}
	return resultWithCounts(s, counts)
}

func resultWithCounts(s string, counts map[string]int) Result {
	res := Result{Text: s, Redacted: len(counts) != 0}
	for name, n := range counts {
		res.Findings = append(res.Findings, Finding{Rule: name, Count: n})
	}
	sort.Slice(res.Findings, func(i, j int) bool { return res.Findings[i].Rule < res.Findings[j].Rule })
	return res
}

// JSONL redacts each JSON line structurally and preserves unparseable lines
// through the normal text rules. It never echoes a candidate secret.
func JSONL(raw []byte) Result {
	result := Result{Text: "", Findings: []Finding{}, Redacted: false}
	counts := map[string]int{}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for i, line := range lines {
		one := Text(line)
		if one.Redacted {
			counts = mergeFindings(counts, one.Findings)
			result.Redacted = true
		}
		result.Text += one.Text
		if i+1 < len(lines) {
			result.Text += "\n"
		}
	}
	for name, count := range counts {
		result.Findings = append(result.Findings, Finding{Rule: name, Count: count})
	}
	sort.Slice(result.Findings, func(i, j int) bool {
		return result.Findings[i].Rule < result.Findings[j].Rule
	})
	return result
}

func mergeFindings(counts map[string]int, findings []Finding) map[string]int {
	for _, finding := range findings {
		counts[finding.Rule] += finding.Count
	}
	return counts
}

var (
	camelBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	// Strong markers also occur inside unseparated names such as SECRETACCESSKEY.
	// Bare "auth" and "token" need boundaries to spare authors and tokenizers.
	credentialPart = regexp.MustCompile(`password|passwd|secret|credential|apikey|privatekey|authorization|` +
		`auth(?:key|code|token|header)|(?:basic|proxy)auth|tokenvalue|tokens?$`)
)

// value starts at the field's first JSON byte in a validated document.
func nestedKey(key, value string) bool {
	key = placeholderPattern.ReplaceAllString(key, "")
	key = strings.ToLower(camelBoundary.ReplaceAllString(key, `${1}_${2}`))
	number := value[0] == '-' || value[0] >= '0' && value[0] <= '9'
	switch key {
	case "max_token":
		return !number
	case "auth_required":
		return value[0] != 't' && value[0] != 'f'
	case "secret_name":
		return value[0] != '"'
	case "tokens":
		if value[0] == '{' && tokenCounts(value) {
			return false
		}
	}
	words := strings.FieldsFunc(key, func(r rune) bool { return !unicode.IsLetter(r) })
	for i, word := range words {
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		switch word {
		case "auth", "oauth":
			if next != "method" && next != "provider" && next != "type" {
				return true
			}
		case "tokens":
			// Usage counters are numbers; a list of tokens is still sensitive.
			if !number && value[0] != 'n' && next != "details" {
				return true
			}
		case "token":
			if next != "count" && next != "usage" && next != "limit" {
				return true
			}
		case "api", "private":
			if next == "key" || next == "keys" {
				return true
			}
		case "secretary", "secretaries", "secretariat":
			continue
		default:
			if credentialPart.MatchString(word) {
				return true
			}
		}
	}
	return false
}

func tokenCounts(value string) bool {
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	_, _ = dec.Token()
	for dec.More() {
		name, _ := dec.Token()
		switch name {
		case "input", "output", "total", "cached", "reasoning", "input_tokens", "output_tokens", "total_tokens":
		default:
			return false
		}
		n, _ := dec.Token()
		if _, ok := n.(json.Number); !ok {
			return false
		}
	}
	return true
}

// RedactImageBytes replaces a complete binary image when a known magic header
// is observed. This is a structural guard, not an image format decoder.
func RedactImageBytes(raw []byte) ([]byte, Finding, bool) {
	signatures := [][]byte{
		{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a},
		{0xff, 0xd8, 0xff},
		[]byte("GIF87a"),
		[]byte("GIF89a"),
		[]byte("BM"),
		[]byte("RIFF"),
		[]byte("II*\x00"),
		[]byte("MM\x00*"),
	}
	for _, signature := range signatures {
		if len(raw) >= len(signature) && string(raw[:len(signature)]) == string(signature) {
			if len(signature) == 4 && string(raw[:4]) == "RIFF" {
				if len(raw) < 12 || string(raw[8:12]) != "WEBP" {
					continue
				}
			}
			return []byte("<IMAGE_BINARY - ask operator>"), Finding{Rule: "image_magic", Count: 1}, true
		}
	}
	return raw, Finding{}, false
}

// Scan reports what would be redacted without modifying the text. Used to
// warn loudly before anything leaves the machine.
func Scan(s string) []Finding {
	return Text(s).Findings
}

// Summary renders findings for a human, never echoing the secret itself.
func Summary(fs []Finding) string {
	if len(fs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fs))
	total := 0
	for _, f := range fs {
		parts = append(parts, fmt.Sprintf("%s x%d", f.Rule, f.Count))
		total += f.Count
	}
	return fmt.Sprintf("%d secret(s) redacted: %s", total, strings.Join(parts, ", "))
}
