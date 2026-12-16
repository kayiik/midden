// Package commitref correlates cited commit SHAs with local Git metadata.
package commitref

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Ref struct {
	SHA    string `json:"sha"`
	URL    string `json:"url,omitempty"`
	Status string `json:"status"`
}

var sha = regexp.MustCompile(`(?i)\b(?:(?:commit|sha(?:-?1)?)[ \t:=#/]+)?([0-9a-f]{7,40})\b`)

// Correlate extracts commit-like SHAs and proves short SHAs against a local
// repository. It never fetches or changes remotes.
func Correlate(workspace, repo, text string) []Ref {
	seen := map[string]bool{}
	out := []Ref{}
	var input strings.Builder
	for len(out) < 64 {
		match := sha.FindStringSubmatchIndex(text)
		if match == nil {
			break
		}
		candidate := strings.ToLower(text[match[2]:match[3]])
		text = text[match[1]:]
		// Bare timestamps and other decimal IDs are not commit citations.
		if seen[candidate] || (match[0] == match[2] && !strings.ContainsAny(candidate, "abcdef")) {
			continue
		}
		seen[candidate] = true
		out = append(out, Ref{SHA: candidate, Status: "unverified"})
		input.WriteString(candidate + "^{commit}\n")
	}
	if len(out) == 0 || workspace == "" {
		return out
	}
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", workspace, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	cmd.Stdin = strings.NewReader(input.String())
	raw, err := cmd.Output()
	if err != nil {
		return out
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != len(out) {
		return out
	}
	var prefix string
	checkedRemote := false
	for i, line := range lines {
		full, kind, _ := strings.Cut(strings.TrimSpace(line), " ")
		if kind != "commit" || !strings.HasPrefix(full, out[i].SHA) {
			continue
		}
		if !checkedRemote {
			prefix = commitURLPrefix(workspace, repo)
			checkedRemote = true
		}
		out[i] = Ref{SHA: full, Status: "verified"}
		if prefix != "" {
			out[i].URL = prefix + full
		}
	}
	return out
}

func commitURLPrefix(workspace, repo string) string {
	remote := strings.TrimSpace(repo)
	if remote == "" && workspace != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, "git", "-C", workspace, "remote", "get-url", "origin")
		if raw, err := cmd.Output(); err == nil {
			remote = strings.TrimSpace(string(raw))
		}
		cancel()
	}
	ownerRepo := githubOwnerRepo(remote)
	if ownerRepo == "" {
		return ""
	}
	return "https://github.com/" + ownerRepo + "/commit/"
}

func githubOwnerRepo(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}
	if strings.HasPrefix(remote, "git@github.com:") {
		remote = strings.TrimPrefix(remote, "git@github.com:")
	} else if parsed, err := url.Parse(remote); err == nil && strings.EqualFold(parsed.Host, "github.com") {
		remote = strings.TrimPrefix(parsed.Path, "/")
	} else if strings.Count(remote, "/") == 1 {
		// Already owner/repository form.
	} else {
		return ""
	}
	remote = strings.TrimSuffix(strings.TrimSpace(remote), ".git")
	parts := strings.Split(strings.Trim(remote, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
