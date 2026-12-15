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

func Locations(text string) []Location {
	result := []Location{}
	for _, rule := range rules {
		for _, match := range rule.Pattern.FindAllStringSubmatchIndex(text, 200) {
			if len(result) >= 200 {
				return result
			}
			group := rule.Group * 2
			if group+1 >= len(match) || match[group] < 0 {
				continue
			}
			start, end := match[group], match[group+1]
			if placeholderPattern.MatchString(text[start:end]) {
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

// rules are ordered most-specific first: a GitHub token should be recognised
// as a GitHub token before a generic high-entropy match claims it.
var rules = []Rule{
	{
		Name:        "image_data_uri",
		Pattern:     regexp.MustCompile(`(?i)\bdata:image/[a-z0-9.+-]+;base64,[A-Za-z0-9+/=\r\n]+\b`),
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
		// Assignments like API_KEY="...", token: '...', secret=...
		Name:        "assigned_secret",
		Pattern:     regexp.MustCompile(`(?i)\b((?:api[_-]?key|secret|password|passwd|token|credential|auth)[a-z_]*)\s*[:=]\s*["']?([^\s"',;)]{8,})["']?`),
		Placeholder: "<SECRET — ask operator>",
		Group:       2,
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

// placeholderPattern recognises text that is already redacted, so repeated
// passes do not nest placeholders.
var placeholderPattern = regexp.MustCompile(`<[A-Z_]+(?: — ask operator)?>`)

// Text redacts secrets from a string.
func Text(s string) Result {
	result := text(s)
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return result
	}
	var value any
	if json.Unmarshal([]byte(trimmed), &value) != nil {
		return result
	}
	nested, findings, changed := redactNestedValue(value)
	if !changed {
		return result
	}
	raw, err := json.Marshal(nested)
	if err != nil {
		return result
	}
	result.Text = string(raw)
	result.Redacted = true
	for name, count := range findings {
		result.Findings = append(result.Findings, Finding{Rule: name, Count: count})
	}
	sort.Slice(result.Findings, func(i, j int) bool {
		return result.Findings[i].Rule < result.Findings[j].Rule
	})
	return result
}

func text(s string) Result {
	res := Result{Text: s}
	counts := map[string]int{}

	for _, rule := range rules {
		rule := rule
		res.Text = rule.Pattern.ReplaceAllStringFunc(res.Text, func(match string) string {
			if placeholderPattern.MatchString(match) {
				return match
			}

			if rule.Group == 0 {
				counts[rule.Name]++
				return rule.Placeholder
			}

			groups := rule.Pattern.FindStringSubmatch(match)
			if len(groups) <= rule.Group || groups[rule.Group] == "" {
				return match
			}
			// Replace only the captured secret, keeping surrounding context
			// so the sentence still reads.
			counts[rule.Name]++
			return strings.Replace(match, groups[rule.Group], rule.Placeholder, 1)
		})
	}

	for name, n := range counts {
		res.Findings = append(res.Findings, Finding{Rule: name, Count: n})
	}
	sort.Slice(res.Findings, func(i, j int) bool { return res.Findings[i].Rule < res.Findings[j].Rule })
	res.Redacted = len(res.Findings) > 0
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

func nestedKey(key string, value any) bool {
	key = camelBoundary.ReplaceAllString(key, `${1}_${2}`)
	words := strings.FieldsFunc(strings.ToLower(key), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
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
			if _, count := value.(float64); !count && value != nil && next != "details" {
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

func redactNestedValue(value any) (any, map[string]int, bool) {
	findings := map[string]int{}
	changed := false
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			if nestedKey(key, child) {
				value[key] = "<SECRET - ask operator>"
				findings["nested_secret"]++
				changed = true
				continue
			}
			redacted, childFindings, childChanged := redactNestedValue(child)
			value[key] = redacted
			if childChanged {
				changed = true
				for name, count := range childFindings {
					findings[name] += count
				}
				if redactedText := text(fmt.Sprint(redacted)); redactedText.Redacted {
					for _, finding := range redactedText.Findings {
						findings[finding.Rule] += finding.Count
					}
				}
			}
		}
	case []any:
		for i, child := range value {
			redacted, childFindings, childChanged := redactNestedValue(child)
			value[i] = redacted
			if childChanged {
				changed = true
				for name, count := range childFindings {
					findings[name] += count
				}
			}
		}
	case string:
		redacted := text(value)
		if redacted.Redacted {
			for _, finding := range redacted.Findings {
				findings[finding.Rule] += finding.Count
			}
			return redacted.Text, findings, true
		}
	}
	return value, findings, changed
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
