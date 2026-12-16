package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var testedVersionsMu sync.RWMutex

// TestedVersions states which recorded agent versions the readers were
// checked with. This is about the writer of a session, not the installed CLI.
var TestedVersions = map[Tool][2]string{
	ToolClaude:   {"2.1.233", "2.1.272"},
	ToolCopilot:  {"1.0.63", "1.0.96"},
	ToolOpencode: {"1.17.11", "1.19.0"},
	ToolCodex:    {"0.147.0", "0.162.1"},
}

// SetTestedVersions updates or adds a harness's declared tested version range.
func SetTestedVersions(tool Tool, versions [2]string) {
	testedVersionsMu.Lock()
	defer testedVersionsMu.Unlock()
	TestedVersions[tool] = versions
}

// TestedVersionRange returns the declared writer-version range for a harness.
func TestedVersionRange(tool Tool) (low, high string, ok bool) {
	testedVersionsMu.RLock()
	defer testedVersionsMu.RUnlock()
	versions, ok := TestedVersions[tool]
	if !ok {
		return "", "", false
	}
	return versions[0], versions[1], true
}

var recordedVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func versionParts(raw string) ([3]int64, string, bool) {
	var numbers [3]int64
	m := recordedVersion.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return numbers, "", false
	}
	for i := range numbers {
		n, err := strconv.ParseInt(m[i+1], 10, 64)
		if err != nil {
			return numbers, "", false
		}
		numbers[i] = n
	}
	for _, part := range strings.Split(m[4], ".") {
		if len(part) > 1 && part[0] == '0' {
			if _, err := strconv.ParseInt(part, 10, 64); err == nil {
				return numbers, "", false
			}
		}
	}
	return numbers, m[4], true
}

func compareVersion(a, b string) (int, bool) {
	x, xp, ok := versionParts(a)
	y, yp, other := versionParts(b)
	if !ok || !other {
		return 0, false
	}
	for i := range x {
		if x[i] < y[i] {
			return -1, true
		}
		if x[i] > y[i] {
			return 1, true
		}
	}
	if xp == yp {
		return 0, true
	}
	if xp == "" {
		return 1, true
	}
	if yp == "" {
		return -1, true
	}
	xs, ys := strings.Split(xp, "."), strings.Split(yp, ".")
	for i := 0; i < len(xs) && i < len(ys); i++ {
		if xs[i] == ys[i] {
			continue
		}
		xn, xe := strconv.ParseInt(xs[i], 10, 64)
		yn, ye := strconv.ParseInt(ys[i], 10, 64)
		if xe == nil && ye == nil {
			if xn < yn {
				return -1, true
			}
			return 1, true
		}
		if xe == nil {
			return -1, true
		}
		if ye == nil {
			return 1, true
		}
		return strings.Compare(xs[i], ys[i]), true
	}
	if len(xs) < len(ys) {
		return -1, true
	}
	return 1, true
}

// Compatibility describes the recorded writer without refusing the read.
// Missing or malformed metadata is unknown, never silently called tested.
func (s Session) Compatibility() (status, warning string) {
	testedVersionsMu.RLock()
	range_, declared := TestedVersions[s.Tool]
	testedVersionsMu.RUnlock()
	if !declared {
		return "unknown", "No tested writer-version range is declared for this source."
	}
	low, valid := compareVersion(s.Version, range_[0])
	high, _ := compareVersion(s.Version, range_[1])
	if !valid {
		return "unknown", fmt.Sprintf("%s session %s: writer version is missing or unrecognised; tested with %s to %s.", s.Tool, s.ID, range_[0], range_[1])
	}
	if low < 0 || high > 0 {
		return "untested", fmt.Sprintf("%s session %s was written by untested agent version %s; tested with %s to %s. The session is still read, but its format may differ.", s.Tool, s.ID, s.Version, range_[0], range_[1])
	}
	return "tested", ""
}
