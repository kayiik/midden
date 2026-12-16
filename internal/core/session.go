// Package core defines the types shared by every adapter and command.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"time"
)

// Tool identifies an AI CLI whose sessions Midden can read.
type Tool string

const (
	ToolCopilot  Tool = "copilot"
	ToolClaude   Tool = "claude"
	ToolOpencode Tool = "opencode"
	ToolCodex    Tool = "codex"
)

// Tools are the tools Midden reads, in the order it lists them.
var (
	Tools   = []Tool{ToolCopilot, ToolClaude, ToolOpencode, ToolCodex}
	toolsMu sync.RWMutex
)

// KnownTool reports whether Midden reads t's sessions.
func KnownTool(t Tool) bool {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	for _, known := range Tools {
		if known == t {
			return true
		}
	}
	return false
}

// RegisterTool adds a source tool exposed by a source plugin. Registration is
// idempotent and preserves the built-in tool order.
func RegisterTool(t Tool) {
	t = Tool(strings.TrimSpace(string(t)))
	if t == "" {
		return
	}
	toolsMu.Lock()
	defer toolsMu.Unlock()
	for _, known := range Tools {
		if known == t {
			return
		}
	}
	Tools = append(Tools, t)
}

// UnregisterTool removes a dynamically registered source tool.
func UnregisterTool(t Tool) {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	filtered := Tools[:0]
	for _, known := range Tools {
		if known != t {
			filtered = append(filtered, known)
		}
	}
	Tools = append([]Tool{}, filtered...)
}

// ToolNames names the tools for a message: "copilot, claude, opencode or codex".
func ToolNames() string {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	names := make([]string, len(Tools))
	for i, t := range Tools {
		names[i] = string(t)
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// SessionKey is a path-salted identity for a source session. Source paths
// prevent a coincidentally identical session id in another store from
// overwriting or correlating with the same record.
type SessionKey struct {
	Tool       Tool   `json:"tool"`
	ID         string `json:"id"`
	SourcePath string `json:"source_path,omitempty"`
}

func NewSessionKey(tool Tool, id, sourcePath string) SessionKey {
	return SessionKey{Tool: tool, ID: strings.TrimSpace(id), SourcePath: sourcePath}
}

func (k SessionKey) Fingerprint() string {
	sum := sha256.Sum256([]byte(string(k.Tool) + "\x00" + k.SourcePath + "\x00" + k.ID))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (k SessionKey) String() string {
	if k.SourcePath == "" {
		return string(k.Tool) + ":" + k.ID
	}
	return k.Fingerprint()
}

// Session is one resumable conversation, normalised across tools.
type Session struct {
	Tool    Tool      `json:"tool"`
	ID      string    `json:"id"`
	Dir     string    `json:"dir"`
	Title   string    `json:"title"`
	Repo    string    `json:"repo,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`

	// Turns is the message/turn count. Bytes is on-disk transcript size.
	Turns int   `json:"turns"`
	Bytes int64 `json:"bytes"`

	// Version is the version of the tool that wrote the session, when its
	// records say; empty when they don't.
	Version        string `json:"version,omitempty"`
	VersionStatus  string `json:"version_status,omitempty"`
	VersionWarning string `json:"version_warning,omitempty"`

	// Live is non-nil when the session is currently open in a running process.
	Live *Live `json:"live,omitempty"`

	// Noise marks automated spawns, health probes and trivial sessions.
	Noise bool `json:"noise"`

	// TranscriptPath is the file backing this session, when there is one.
	TranscriptPath string `json:"transcript_path,omitempty"`

	// Key is the path-salted SessionKey fingerprint identifying this session.
	Key string `json:"session_key,omitempty"`
}

// SessionKey returns the path-salted identity for this session.
func (s Session) SessionKey() SessionKey {
	sourcePath := s.TranscriptPath
	if sourcePath == "" {
		sourcePath = s.Dir
	}
	// A qualified ID is a handle for the original source, not a new input
	// to its fingerprint. A native ID can itself contain a tilde.
	if cut := strings.LastIndexByte(s.ID, '~'); cut > 0 && s.Key != "" {
		key := NewSessionKey(s.Tool, s.ID[:cut], sourcePath)
		if key.Fingerprint() == s.Key && key.QualifiedID() == s.ID {
			return key
		}
	}
	return NewSessionKey(s.Tool, s.ID, sourcePath)
}

// ShortSalt returns a deterministic 8-hex-character salt derived from the path-salted fingerprint.
func (k SessionKey) ShortSalt() string {
	fp := strings.TrimPrefix(k.Fingerprint(), "sha256:")
	if len(fp) >= 8 {
		return fp[:8]
	}
	return fp
}

func (k SessionKey) QualifiedID() string { return k.ID + "~" + k.ShortSalt() }

// ResolveSessionKeys stamps every session with its path-salted SessionKey
// fingerprint, deduplicates identical keys (keeping the newest record), and
// disambiguates distinct source paths that share the same (tool, id) so they
// never collide in listings or indexes.
func ResolveSessionKeys(sessions []Session) []Session {
	if len(sessions) == 0 {
		return sessions
	}
	type indexed struct {
		pos     int
		session Session
		key     SessionKey
	}
	byFingerprint := map[string]indexed{}
	order := make([]string, 0, len(sessions))
	for i, s := range sessions {
		k := s.SessionKey()
		fp := k.Fingerprint()
		s.Key = fp
		if existing, ok := byFingerprint[fp]; ok {
			if s.Updated.After(existing.session.Updated) {
				existing.session = s
				byFingerprint[fp] = existing
			}
			continue
		}
		byFingerprint[fp] = indexed{pos: i, session: s, key: k}
		order = append(order, fp)
	}

	// Count how many distinct fingerprints share each (Tool, ID).
	type pair struct {
		tool Tool
		id   string
	}
	pairCounts := map[pair]int{}
	for _, fp := range order {
		item := byFingerprint[fp]
		pairCounts[pair{item.session.Tool, item.session.ID}]++
	}

	out := make([]Session, 0, len(order))
	for _, fp := range order {
		item := byFingerprint[fp]
		if pairCounts[pair{item.session.Tool, item.session.ID}] > 1 {
			item.session.ID = item.key.QualifiedID()
		}
		out = append(out, item.session)
	}
	return out
}

// Live describes a session that is open right now.
type Live struct {
	PID    int    `json:"pid"`
	Status string `json:"status,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Span is how long the session has been alive. A large span with a recent
// Updated is the signature of an idle-but-open session, which age alone hides.
func (s Session) Span() time.Duration {
	if s.Created.IsZero() || s.Updated.Before(s.Created) {
		return 0
	}
	return s.Updated.Sub(s.Created)
}

// SpanDays is Span in fractional days.
func (s Session) SpanDays() float64 { return s.Span().Hours() / 24 }

// Age is how long since the session was last touched.
func (s Session) Age() time.Duration { return time.Since(s.Updated) }

// DirExists reports whether the session's workspace still exists. Resuming
// into a deleted directory fails, so this is checked before offering a command.
func (s Session) DirExists() bool {
	if s.Dir == "" {
		return false
	}
	fi, err := os.Stat(s.Dir)
	return err == nil && fi.IsDir()
}

// Risk classifies a session's likelihood of failing to resume.
type Risk int

const (
	RiskNone Risk = iota
	RiskWatch
	RiskWarn
	RiskCritical
)

func (r Risk) String() string {
	switch r {
	case RiskCritical:
		return "critical"
	case RiskWarn:
		return "warn"
	case RiskWatch:
		return "watch"
	default:
		return "ok"
	}
}

// Resume-failure thresholds.
//
// Copilot CLI stores a per-session events.jsonl alongside its SQLite metadata.
// Above roughly 680 MiB, `copilot --resume` times out after ~18s, logs a
// "Deferred resume" warning, and silently starts a NEW session instead. This
// was observed destroying four sessions (774/740/687/681 MiB) on one machine.
//
// Thresholds are deliberately conservative: the cost of an early warning is a
// handoff, the cost of a late one is losing days of work.
const (
	RiskWatchBytes    int64 = 300 << 20 // 300 MiB
	RiskWarnBytes     int64 = 450 << 20 // 450 MiB
	RiskCriticalBytes int64 = 640 << 20 // 640 MiB
)

// Risk scores a session against the resume cliff. Only tools that keep a
// single monolithic transcript are affected.
func (s Session) Risk() Risk {
	switch {
	case s.Bytes >= RiskCriticalBytes:
		return RiskCritical
	case s.Bytes >= RiskWarnBytes:
		return RiskWarn
	case s.Bytes >= RiskWatchBytes:
		return RiskWatch
	default:
		return RiskNone
	}
}

// Adapter reads sessions for one AI CLI. Implementations MUST open every
// source store read-only: a live CLI may be writing to it concurrently.
type Adapter interface {
	// Tool identifies the CLI this adapter reads.
	Tool() Tool

	// Available reports whether this tool's data is present on the machine.
	Available() bool

	// Sessions returns every session matching the scope.
	Sessions(Scope) ([]Session, error)

	// ResumeCmd returns the shell command that resumes the session, assuming
	// the caller is already in the session's directory.
	ResumeCmd(s Session, instruction string) string

	// Footprint is the total bytes this tool occupies on disk, including
	// caches and indexes that no individual session accounts for. Per-session
	// transcript bytes rarely sum to it.
	Footprint() int64
}

// Scope narrows a query. The zero value matches everything.
//
// Scoping keeps expensive operations bounded: nobody needs to read 36 GB of
// sessions blind. It exists on read commands so the same filters compose
// downstream.
type Scope struct {
	Tools     []Tool
	Days      int    // 0 = unbounded; calendar days, not exact hours
	Workspace string // substring match against Dir
	Repo      string
	IDPrefix  string
	// IDs selects exact session identifiers. It composes with IDPrefix for
	// callers that have one authoritative composite tool:id selection.
	IDs          []string
	IncludeNoise bool
	Limit        int

	// WithSizes requests per-session byte accounting for tools that store
	// transcripts inside a database rather than as files. Measured cost on a
	// 341k-row store: ~190s. Opt-in only, never on a default path.
	WithSizes bool
}

// Since returns the cutoff time, or the zero time when unbounded.
// Calendar-day granularity keeps every adapter consistent; mixing exact-hour
// and calendar-day cutoffs across adapters produces windows that disagree.
func (sc Scope) Since() time.Time {
	if sc.Days <= 0 {
		return time.Time{}
	}
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return midnight.AddDate(0, 0, -sc.Days)
}

// WantsTool reports whether the scope includes a tool.
func (sc Scope) WantsTool(t Tool) bool {
	if len(sc.Tools) == 0 {
		return true
	}
	for _, x := range sc.Tools {
		if x == t {
			return true
		}
	}
	return false
}

// Match applies the scope's filters to a session.
func (sc Scope) Match(s Session) bool {
	if !sc.WantsTool(s.Tool) {
		return false
	}
	if s.Noise && !sc.IncludeNoise {
		return false
	}
	if cutoff := sc.Since(); !cutoff.IsZero() && s.Updated.Before(cutoff) {
		return false
	}
	if sc.Workspace != "" && !containsFold(s.Dir, sc.Workspace) {
		return false
	}
	if sc.Repo != "" && !containsFold(s.Repo, sc.Repo) {
		return false
	}
	if sc.IDPrefix != "" && !strings.HasPrefix(s.ID, sc.IDPrefix) {
		return false
	}
	if len(sc.IDs) > 0 && !sc.WantsID(s.ID) {
		return false
	}
	return true
}

// WantsID reports whether an exact-id scope includes id.
func (sc Scope) WantsID(id string) bool {
	if len(sc.IDs) == 0 {
		return true
	}
	for _, want := range sc.IDs {
		if want == id {
			return true
		}
	}
	return false
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
