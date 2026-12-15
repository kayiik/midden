// Package find searches session TRANSCRIPT CONTENT, not just metadata.
//
// The product question is "find my recent work on X". Every existing filter
// answers a different one: tool, repo, workspace and day range are facts about
// where a session lived, and Title is only its FIRST PROMPT. Measured on this
// machine, "module-v2" matched ZERO of 400 session titles while seven of the
// forty most recent transcripts contained it -- the work was there and
// unfindable.
//
// That gap made a chicken-and-egg: evidence is searchable once mined, and you
// cannot know which sessions to mine without searching them first.
package find

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/redact"
)

// Hit is one session whose transcript matched.
type Hit struct {
	Session core.Session `json:"session"`

	// Matches is how many lines matched, a rough relevance signal: a session
	// that mentions a topic once is not the same as one built around it.
	Matches int `json:"matches"`

	// Excerpt is the first matching line, bounded, single-line and
	// credential-filtered, so a caller can show WHY a session matched rather
	// than asking the user to trust it.
	Excerpt        string `json:"excerpt"`
	RecordIndex    *int64 `json:"record_index,omitempty"`
	RecordSelector string `json:"record_selector,omitempty"`
}

// Options bound the scan. Defaults keep an interactive search interactive.
type Options struct {
	// MaxSessions caps how many sessions are opened at all.
	MaxSessions int

	// MaxBytesPerSession caps how much of one transcript is read.
	//
	// Measured on this machine before choosing a value: the first match sat at
	// 8.6, 11.6 and 20.7 MiB in three real transcripts. An 8 MiB cap found
	// NONE of them and reported "no session contains it" -- a bound that
	// silently excluded exactly the long working sessions a user searches for.
	//
	// A cap is still needed (1.2 GiB across 1173 files), but it must not be
	// smaller than the sessions people actually work in. Reading is sequential
	// and stops at the first match, so the common case never pays the ceiling.
	MaxBytesPerSession int64

	// MaxHits limits returned hits after ranking the scanned candidates.
	MaxHits int
}

const (
	defaultMaxSessions = 300
	defaultMaxBytes    = 64 << 20
	defaultMaxHits     = 25
	excerptLimit       = 160
	excerptLead        = 60
	matchCountCeiling  = 50

	// filterMargin is how much text around a match passes credential
	// filtering before the excerpt is clipped. It is wider than any credential
	// shape the filter recognises, so a credential crossing the excerpt edge is
	// replaced whole instead of surviving as an unrecognisable fragment.
	filterMargin = 8 << 10
)

func (o Options) withDefaults() Options {
	if o.MaxSessions <= 0 {
		o.MaxSessions = defaultMaxSessions
	}
	if o.MaxBytesPerSession <= 0 {
		o.MaxBytesPerSession = defaultMaxBytes
	}
	if o.MaxHits <= 0 {
		o.MaxHits = defaultMaxHits
	}
	return o
}

// Result reports what matched AND what was not looked at.
//
// A search that silently stops at a bound reports a number the user reads as
// complete. Scanned and Truncated travel with Hits so the count carries its own
// denominator, the same reason sessions.list ships excluded_noise.
type Result struct {
	// Hits is never nil, so an empty answer encodes as [].
	Hits []Hit `json:"hits"`

	// Scanned is how many sessions were actually opened.
	Scanned int `json:"scanned"`

	// Skipped is how many were in scope but not opened, because a bound was
	// reached. Non-zero means this is a partial answer.
	Skipped int `json:"skipped"`

	// Truncated reports that a source inventory or transcript was read only in part.
	Truncated  bool `json:"truncated"`
	Matched    int  `json:"matched"`
	Omitted    int  `json:"omitted"`
	Offset     int  `json:"offset,omitempty"`
	NextOffset *int `json:"next_offset,omitempty"`
}

// Sessions searches transcript content for a query, newest first.
//
// Newest-first is deliberate: "my recent work on X" is the question being
// asked, and it also means a bounded scan spends its budget where the answer
// most likely is.
func Sessions(sessions []core.Session, query string, opt Options) Result {
	opt = opt.withDefaults()
	out := Result{Hits: []Hit{}}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return out
	}

	ordered := make([]core.Session, len(sessions))
	copy(ordered, sessions)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Updated.Equal(ordered[j].Updated) {
			return string(ordered[i].Tool)+ordered[i].ID < string(ordered[j].Tool)+ordered[j].ID
		}
		return ordered[i].Updated.After(ordered[j].Updated)
	})

	for _, s := range ordered {
		if out.Scanned >= opt.MaxSessions {
			out.Skipped++
			continue
		}
		if s.TranscriptPath == "" && s.Tool != core.ToolOpencode {
			out.Skipped++
			continue
		}
		hit, partial, err := scan(s, q, opt.MaxBytesPerSession)
		if err != nil {
			// A transcript that cannot be read is SKIPPED, not fatal: a live
			// CLI may hold a lock, and refusing the whole search because one
			// file is busy answers nothing.
			out.Skipped++
			continue
		}
		out.Scanned++
		if partial {
			out.Truncated = true
		}
		if hit.Matches > 0 {
			if hit.RecordIndex != nil {
				hit.RecordSelector = fmt.Sprintf("%s:%s:%d", s.Tool, s.ID, *hit.RecordIndex)
			}
			out.Hits = append(out.Hits, hit)
		}
	}

	// Most matches first: a session built around a topic outranks one that
	// mentions it once.
	sort.SliceStable(out.Hits, func(i, j int) bool {
		a, b := out.Hits[i], out.Hits[j]
		if a.Matches != b.Matches {
			return a.Matches > b.Matches
		}
		if !a.Session.Updated.Equal(b.Session.Updated) {
			return a.Session.Updated.After(b.Session.Updated)
		}
		return string(a.Session.Tool)+a.Session.ID < string(b.Session.Tool)+b.Session.ID
	})
	out.Matched = len(out.Hits)
	if len(out.Hits) > opt.MaxHits {
		out.Omitted = len(out.Hits) - opt.MaxHits
		out.Hits = out.Hits[:opt.MaxHits]
	}
	return out
}

func scan(s core.Session, q string, maxBytes int64) (Hit, bool, error) {
	if s.Tool == core.ToolOpencode {
		return scanDatabase(s, q, maxBytes)
	}
	f, err := os.Open(s.TranscriptPath)
	if err != nil {
		return Hit{}, false, err
	}
	defer f.Close()

	hit := Hit{Session: s}
	var read int64
	var index int64 = -1
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)

	for sc.Scan() {
		index++
		line := sc.Bytes()
		read += int64(len(line)) + 1
		if read > maxBytes {
			return hit, true, nil
		}
		if !strings.Contains(strings.ToLower(string(line)), q) {
			continue
		}
		hit.Matches++
		if hit.Excerpt == "" {
			candidate := extractReadableLineText(string(line), q)
			hit.Excerpt = excerpt(candidate, q)
			position := index
			hit.RecordIndex = &position
		}
		// Enough to rank and to show why. Counting every occurrence in a
		// 26 MiB transcript costs real time and changes no decision.
		if hit.Matches >= matchCountCeiling {
			return hit, true, nil
		}
	}
	// A scanner error mid-file still returns what was found: a partial answer
	// that says so beats discarding real matches.
	return hit, sc.Err() != nil, nil
}

func scanDatabase(s core.Session, q string, maxBytes int64) (Hit, bool, error) {
	hit, partial := Hit{Session: s}, false
	reader, ok := adapter.Find(s.Tool).(interface {
		SearchRecords(core.Session, func(int64, string, int64) bool) error
	})
	if !ok {
		return hit, false, os.ErrNotExist
	}
	var read int64
	err := reader.SearchRecords(s, func(index int64, text string, bytes int64) bool {
		read += bytes
		if read > maxBytes {
			partial = true
			return false
		}
		if !strings.Contains(strings.ToLower(text), q) {
			return true
		}
		hit.Matches++
		if hit.Excerpt == "" {
			hit.Excerpt = excerpt(text, q)
			position := index
			hit.RecordIndex = &position
		}
		if hit.Matches >= matchCountCeiling {
			partial = true
			return false
		}
		return true
	})
	if err != nil && read > 0 {
		return hit, true, nil
	}
	return hit, partial, err
}

// extractReadableLineText pulls human-readable message text out of a JSONL
// transcript line when that text contains q, avoiding raw JSON metadata in
// search excerpts while falling back safely to the original line.
func extractReadableLineText(line, q string) string {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 2 || trimmed[0] != '{' {
		return line
	}
	var doc map[string]any
	if json.Unmarshal([]byte(trimmed), &doc) != nil {
		return line
	}
	var candidates []string
	var collect func(v any)
	collect = func(v any) {
		switch val := v.(type) {
		case string:
			if val != "" {
				candidates = append(candidates, val)
			}
		case []any:
			for _, item := range val {
				collect(item)
			}
		case map[string]any:
			for _, key := range []string{"content", "text", "summary", "title", "message", "data", "payload", "parts", "result", "detailedContent", "textResultForLlm"} {
				if child, ok := val[key]; ok {
					collect(child)
				}
			}
		}
	}
	collect(doc)
	for _, text := range candidates {
		if strings.Contains(strings.ToLower(text), q) {
			return text
		}
	}
	return line
}

// jsonEscapes decodes the string escapes of a raw record line, so credential
// filtering sees text such as KEY="value" as written rather than its encoding.
var jsonEscapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\/`, `/`, `\n`, " ", `\r`, " ", `\t`, " ")

// excerpt returns a bounded, single-line window around the match, so a caller
// can show why a session matched without dumping a transcript line.
//
// The neighbourhood of the match is decoded and credential-filtered before it
// is clipped: filtering a clipped excerpt could leave a credential fragment
// too short to recognise.
func excerpt(line, q string) string {
	flat := strings.Join(strings.Fields(line), " ")
	at := strings.Index(strings.ToLower(flat), q)
	if at < 0 {
		at = 0
	}
	lo := runeStart(flat, max(0, at-filterMargin))
	hi := runeStart(flat, min(len(flat), at+len(q)+filterMargin))
	window := strings.Join(strings.Fields(jsonEscapes.Replace(flat[lo:hi])), " ")
	window = redact.Text(window).Text

	pos := strings.Index(strings.ToLower(window), q)
	if pos < 0 {
		// The match was inside a filtered credential or an escape sequence;
		// keep its approximate place.
		pos = min(at-lo, len(window))
	}
	start := runeStart(window, max(0, pos-excerptLead))
	end := runeStart(window, min(len(window), start+excerptLimit))
	out := window[start:end]
	if lo > 0 || start > 0 {
		out = "…" + out
	}
	if hi < len(flat) || end < len(window) {
		out += "…"
	}
	return out
}

// runeStart moves i back to a rune boundary, so a cut never splits a
// multi-byte character.
func runeStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}
