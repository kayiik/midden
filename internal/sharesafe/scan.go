// Package sharesafe reports sharing-review candidates without printing them.
package sharesafe

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kayiik/midden/internal/redact"
)

type Policy struct {
	PrivateNames           []string `json:"private_names"`
	AllowedHosts           []string `json:"allowed_hosts"`
	AllowedEmails          []string `json:"allowed_emails"`
	AllowedPaths           []string `json:"allowed_paths"`
	ReviewedImageURISHA256 []string `json:"reviewed_image_uri_sha256"`
}

type Finding struct {
	Category       string `json:"category"`
	Rule           string `json:"rule"`
	Line           int    `json:"line"`
	Column         int    `json:"column"`
	EndLine        int    `json:"end_line"`
	EndColumn      int    `json:"end_column"`
	Fix            string `json:"fix"`
	ImageURISHA256 string `json:"image_uri_sha256,omitempty"`
}

const MaxFindings = 200

var email = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
var urlHost = regexp.MustCompile(`(?i)\b(?:https?|wss?)://(?:[^\s/@]+@)?([a-z0-9][a-z0-9.-]*|\[[0-9a-f:]+\])`)
var localHost = regexp.MustCompile(`(?i)\b(?:[a-z0-9-]+\.)+(?:internal|local|lan)\b|\blocalhost\b`)
var ipv4 = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
var privatePath = regexp.MustCompile(`(?i)\b[A-Z]:[\\/][^\s"'<>]+|/(?:home|Users|root|srv|var|opt|mnt|tmp|etc)/[^\s"'<>]+`)

func allowed(value string, list []string) bool {
	for _, entry := range list {
		if strings.EqualFold(value, entry) {
			return true
		}
	}
	return false
}

func exampleHost(host string) bool {
	host = strings.ToLower(host)
	return host == "example.com" || host == "example.org" || host == "example.net" || strings.HasSuffix(host, ".invalid")
}

// Scan reports offsets as human-readable line/column locations. Neither a
// candidate value nor surrounding source text is included in the result.
func Scan(text string, policy Policy) []Finding {
	type located struct {
		start, end int
		finding    Finding
	}
	items := []located{}
	seen := map[string]bool{}
	position := func(offset int) (int, int) {
		prefix := text[:offset]
		line := strings.Count(prefix, "\n") + 1
		start := strings.LastIndex(prefix, "\n") + 1
		return line, utf8.RuneCountInString(prefix[start:]) + 1
	}
	add := func(start, end int, category, rule, fix string) {
		if len(items) >= MaxFindings {
			return
		}
		line, column := position(start)
		endLine, endColumn := position(end)
		// Several rules can see a host; a location/category is shown once.
		key := category + ":" + strconv.Itoa(start) + ":" + strconv.Itoa(end)
		if seen[key] {
			return
		}
		seen[key] = true
		finding := Finding{Category: category, Rule: rule, Line: line, Column: column, EndLine: endLine, EndColumn: endColumn, Fix: fix}
		if category == "embedded_media" {
			digest := sha256.Sum256([]byte(text[start:end]))
			finding.ImageURISHA256 = hex.EncodeToString(digest[:])
		}
		items = append(items, located{start, end, finding})
	}
	for _, match := range redact.Locations(text) {
		if match.Rule == "image_data_uri" {
			add(match.Start, match.End, "embedded_media", match.Rule, "Visually review the embedded image. Remove or replace private content; for a reviewed image, use its image_uri_sha256 from --json.")
			continue
		}
		add(match.Start, match.End, "credential", match.Rule, "Replace the credential with an actionable placeholder; keep the real value in its existing secret store.")
	}
	for _, match := range email.FindAllStringIndex(text, MaxFindings+1) {
		value := text[match[0]:match[1]]
		_, domain, _ := strings.Cut(value, "@")
		if !exampleHost(domain) && !allowed(value, policy.AllowedEmails) {
			add(match[0], match[1], "email", "email", "Remove the address, use a role/example address, or explicitly allow an intended public contact in the policy.")
		}
	}
	for _, match := range urlHost.FindAllStringSubmatchIndex(text, MaxFindings+1) {
		start, end := match[2], match[3]
		host := text[start:end]
		if !exampleHost(host) && !allowed(host, policy.AllowedHosts) {
			add(start, end, "hostname", "url_host", "Use an example host or explicitly allow this intended public host in the policy.")
		}
	}
	for _, match := range localHost.FindAllStringIndex(text, MaxFindings+1) {
		if !allowed(text[match[0]:match[1]], policy.AllowedHosts) {
			add(match[0], match[1], "hostname", "private_host", "Replace the internal host with an example or role name.")
		}
	}
	for _, match := range ipv4.FindAllStringIndex(text, MaxFindings+1) {
		host := text[match[0]:match[1]]
		if _, err := netip.ParseAddr(host); err == nil && !allowed(host, policy.AllowedHosts) {
			add(match[0], match[1], "hostname", "ip_address", "Use a documentation/example address or explicitly allow this intended address.")
		}
	}
	for _, match := range privatePath.FindAllStringIndex(text, MaxFindings+1) {
		if !allowed(text[match[0]:match[1]], policy.AllowedPaths) {
			add(match[0], match[1], "private_path", "absolute_path", "Use a portable relative path or an example user/workspace path.")
		}
	}
	for i, name := range policy.PrivateNames {
		if strings.TrimSpace(name) == "" {
			continue
		}
		pattern := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(name))
		for _, match := range pattern.FindAllStringIndex(text, MaxFindings+1) {
			add(match[0], match[1], "configured_name", "private_name_"+strconv.Itoa(i+1), "Replace the configured name with a generic role or public example.")
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].start != items[j].start {
			return items[i].start < items[j].start
		}
		return items[i].finding.Category < items[j].finding.Category
	})
	result := []Finding{}
	for _, item := range items {
		result = append(result, item.finding)
	}
	return result
}
