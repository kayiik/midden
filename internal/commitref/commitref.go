// Package commitref correlates cited commit SHAs with local Git metadata.
package commitref

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Ref struct {
	SHA    string `json:"sha"`
	URL    string `json:"url,omitempty"`
	Status string `json:"status"`
}

var sha = regexp.MustCompile(`(?i)\b[0-9a-f]{7,40}\b`)

// Correlate extracts commit-like SHAs and proves short SHAs against a local
// repository. It never fetches or changes remotes.
func Correlate(workspace, repo, text string) []Ref {
	seen := map[string]bool{}
	out := []Ref{}
	for _, candidate := range sha.FindAllString(text, 64) {
		candidate = strings.ToLower(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true

		status := "unverified"
		full := candidate
		if workspace != "" {
			if dir, err := filepath.Abs(workspace); err == nil {
				if _, err := os.Stat(dir); err == nil {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--verify", candidate+"^{commit}")
					if raw, err := cmd.Output(); err == nil {
						full = strings.ToLower(strings.TrimSpace(string(raw)))
						status = "verified"
					}
					cancel()
				}
			}
		}
		if status != "verified" {
			out = append(out, Ref{SHA: candidate, Status: status})
			continue
		}
		ref := Ref{SHA: full, Status: status}
		if link := commitURL(workspace, repo, full); link != "" {
			ref.URL = link
		}
		out = append(out, ref)
	}
	return out
}

func commitURL(workspace, repo, sha string) string {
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
	return "https://github.com/" + ownerRepo + "/commit/" + sha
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
