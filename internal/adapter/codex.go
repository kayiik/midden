package adapter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
)

// Codex reads OpenAI Codex CLI sessions.
//
// Codex writes one JSONL rollout per session under sessions/YYYY/MM/DD, named
// rollout-<start time>-<session id>.jsonl. Each record is {"timestamp",
// "type", "payload"}. The first is session_meta: the session's id, its
// working directory, how it started and the version of the CLI that wrote
// it; a later session_meta describes a session this one was forked from.
// The conversation is the response_item messages: what the person typed and
// the assistant's answers, among developer instructions and context the CLI
// injects, which are not conversation. event_msg records repeat parts of it
// for the CLI's own display.
type Codex struct {
	Root string
}

func NewCodex() *Codex { return &Codex{Root: homeJoin(".codex")} }

func (c *Codex) Tool() core.Tool { return core.ToolCodex }

func (c *Codex) sessionsDir() string { return filepath.Join(c.Root, "sessions") }

func (c *Codex) Available() bool {
	fi, err := os.Stat(c.sessionsDir())
	return err == nil && fi.IsDir()
}

// Footprint covers the whole Codex data directory, not just rollouts.
func (c *Codex) Footprint() int64 { return dirSize(c.Root) }

// codexSessionID matches a session id: a UUID.
var codexSessionID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// codexRollout matches a rollout's file name and captures its session id.
var codexRollout = regexp.MustCompile(`^rollout-.+-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)

func (c *Codex) Sessions(sc core.Scope) ([]core.Session, error) {
	cutoff := sc.Since()
	root := c.sessionsDir()
	if fi, err := os.Lstat(root); err != nil {
		return nil, fmt.Errorf("codex sessions: %w", err)
	} else if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		// WalkDir does not follow a linked root; resolve it, as for Claude.
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("codex sessions link: %w", err)
		}
		root = resolved
	}

	read, problems := 0, 0
	var out []core.Session
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// An unreadable subtree makes the result partial, never empty.
			problems++
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			problems++
			return nil
		}
		match := codexRollout.FindStringSubmatch(d.Name())
		if match == nil {
			return nil
		}
		id := match[1]
		if !sc.WantsID(id) {
			return nil
		}
		fi, ferr := d.Info()
		if ferr != nil {
			problems++
			return nil
		}
		if fi.Size() == 0 {
			return nil
		}
		updated := fi.ModTime()
		if !cutoff.IsZero() && updated.Before(cutoff) {
			return nil
		}
		var p codexPeek
		if e, hit := cachedPeek(path, fi.Size(), updated); hit {
			p = codexPeek{cwd: e.Cwd, title: e.Title, created: e.Created, version: e.Version, noise: e.Noise}
			if p.version == "" {
				p.version = peekCodex(path).version
			}
		} else {
			read++
			reportProgress(fmt.Sprintf("reading codex rollout %d (%s)", read, byteCount(fi.Size())))
			p = peekCodex(path)
			p.noise = p.subagent || core.IsNoise(p.title, filepath.Clean(p.cwd), 2)
		}
		if p.cwd == "" {
			// Not identifiable as a session; keep any index row rather than
			// delete it on an ambiguous parse.
			problems++
			return nil
		}
		s := core.Session{
			Tool:           core.ToolCodex,
			ID:             id,
			Dir:            filepath.Clean(p.cwd),
			Title:          core.CleanTitle(p.title),
			Created:        p.created,
			Updated:        updated,
			Bytes:          fi.Size(),
			Version:        p.version,
			Noise:          p.noise,
			TranscriptPath: path,
		}
		if s.Created.IsZero() {
			s.Created = updated
		}
		if sc.Match(s) {
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("codex: %w", err)
	}
	if problems > 0 {
		return out, fmt.Errorf("codex: skipped %d unreadable or unidentifiable rollout(s); result is partial", problems)
	}
	return out, nil
}

// ResumeCmd resumes a session in Codex CLI, from its working directory.
func (c *Codex) ResumeCmd(s core.Session, instruction string) string {
	if instruction != "" {
		return fmt.Sprintf("codex resume %s %s", s.ID, shellQuote(instruction))
	}
	return "codex resume " + s.ID
}

// transcriptFor finds the rollout of a session id.
func (c *Codex) transcriptFor(sessionID string) (string, error) {
	if !codexSessionID.MatchString(sessionID) {
		return "", fmt.Errorf("codex session %s not found", sessionID)
	}
	matches, err := filepath.Glob(filepath.Join(c.sessionsDir(), "*", "*", "*", "rollout-*-"+sessionID+".jsonl"))
	if err != nil || len(matches) != 1 {
		return "", fmt.Errorf("codex session %s not found", sessionID)
	}
	return matches[0], nil
}

// codexRecord is one rollout record, with its payload left for each reader.
type codexRecord struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// codexPeek is what describes a session in a list.
type codexPeek struct {
	cwd, title, version string
	created             time.Time
	subagent, noise     bool
}

// codexPeekLines caps how much of a rollout is read to describe it: the
// first message the person typed comes within the first few dozen records.
const codexPeekLines = 200

// peekCodex reads a rollout's session_meta and the first message the person
// typed, which becomes its title; a session with none, such as one a
// helper agent ran, is titled by the first message it was given.
func peekCodex(path string) codexPeek {
	var p codexPeek
	firstGiven, metaSeen, lines := "", false, 0
	eachLine(path, func(line []byte) bool {
		if lines++; lines > codexPeekLines {
			return false
		}
		var rec codexRecord
		if json.Unmarshal(line, &rec) != nil {
			return true
		}
		switch rec.Type {
		case "session_meta":
			if metaSeen {
				return true
			}
			metaSeen = true
			var meta struct {
				Timestamp  string          `json:"timestamp"`
				Cwd        string          `json:"cwd"`
				CLIVersion string          `json:"cli_version"`
				Source     json.RawMessage `json:"source"`
			}
			json.Unmarshal(rec.Payload, &meta)
			p.cwd, p.version = meta.Cwd, strings.TrimSpace(meta.CLIVersion)
			if p.created = parseISO(meta.Timestamp); p.created.IsZero() {
				p.created = parseISO(rec.Timestamp)
			}
			p.subagent = codexSubagent(meta.Source)
		case "response_item":
			role, text, injected := codexMessage(rec.Payload)
			if role != "user" || strings.TrimSpace(text) == "" {
				return true
			}
			if !injected {
				p.title = text
				return false
			}
			if firstGiven == "" {
				firstGiven = text
			}
		}
		return true
	})
	if p.title == "" {
		p.title = firstGiven
	}
	return p
}

// codexSubagent reports a session a helper agent ran for another: a review,
// a guardian or a spawned thread. Its source names the subagent.
func codexSubagent(raw json.RawMessage) bool {
	var source map[string]json.RawMessage
	if json.Unmarshal(raw, &source) != nil {
		return false
	}
	_, subagent := source["subagent"]
	return subagent
}

// codexMessage reads a response_item payload as a message: its role, its
// text, and whether it is injected rather than conversation: developer
// instructions, or context the CLI puts in a user message, which opens with
// a tag such as <environment_context>, or with the AGENTS.md instructions.
func codexMessage(raw json.RawMessage) (role, text string, injected bool) {
	var message struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &message) != nil || message.Type != "message" {
		return "", "", false
	}
	var texts []string
	for _, part := range message.Content {
		switch part.Type {
		case "input_text", "output_text", "text":
			if strings.TrimSpace(part.Text) != "" {
				texts = append(texts, part.Text)
			}
		}
	}
	text = strings.Join(texts, "\n")
	switch message.Role {
	case "developer", "system":
		return message.Role, text, true
	case "user":
		opening := strings.TrimSpace(text)
		return "user", text, codexInjectedContext.MatchString(opening) || strings.HasPrefix(opening, codexAgentsFile)
	}
	return message.Role, text, false
}

// codexAgentsFile opens the AGENTS.md instructions Codex puts in a user
// message.
const codexAgentsFile = "# AGENTS.md instructions for "

// codexInjectedContext matches the opening of context Codex injects into a
// user message: a tag whose name is several words, joined by underscores or
// spaces, with optional attributes, as <environment_context>,
// <user_action> or <codex_internal_context source="goal">. Markup a person
// pastes, such as <div> or <a href="...">, doesn't match.
var codexInjectedContext = regexp.MustCompile(`^<[a-z]+(?:[_ ][a-z]+)+(?:\s[^>]*)?>`)

// codexKind names a record for the assay classes: <type>.<payload type>, or
// codex.instructions for injected messages; a tool's output carries the role
// tool.
func codexKind(rec codexRecord) (kind, role string) {
	var payload struct {
		Type string `json:"type"`
	}
	json.Unmarshal(rec.Payload, &payload)
	kind = rec.Type
	if payload.Type != "" {
		kind += "." + payload.Type
	}
	switch kind {
	case "response_item.message":
		role, _, injected := codexMessage(rec.Payload)
		if injected {
			return "codex.instructions", ""
		}
		return kind, role
	case "response_item.function_call_output", "response_item.custom_tool_call_output":
		return kind, "tool"
	}
	return kind, ""
}

// codexTokens is a token_count's cumulative usage.
type codexTokens struct {
	Input      int64 `json:"input_tokens"`
	Cached     int64 `json:"cached_input_tokens"`
	CacheWrite int64 `json:"cache_write_input_tokens"`
	Output     int64 `json:"output_tokens"`
	Reasoning  int64 `json:"reasoning_output_tokens"`
	Total      int64 `json:"total_tokens"`
}

// Usage reads what a Codex session consumed. Codex reports the session's
// running totals with every model call; the last report holds them all, and
// each rise in them is one call. Input is reported without the cached input,
// which is reported apart, as Claude Code reports them. The model is the one
// the latest turn ran on.
func (c *Codex) Usage(sessionID string) (cost.Usage, error) {
	path, err := c.transcriptFor(sessionID)
	if err != nil {
		return cost.Usage{}, err
	}
	var (
		u     cost.Usage
		total codexTokens
	)
	err = eachLine(path, func(line []byte) bool {
		if !containsAny(line, `"token_count"`, `"turn_context"`, `"task_complete"`) {
			return true
		}
		var rec codexRecord
		if json.Unmarshal(line, &rec) != nil {
			return true
		}
		switch rec.Type {
		case "turn_context":
			var turn struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(rec.Payload, &turn) == nil && turn.Model != "" {
				u.Model = turn.Model
			}
		case "event_msg":
			var event struct {
				Type       string `json:"type"`
				DurationMS int64  `json:"duration_ms"`
				Info       *struct {
					Total codexTokens `json:"total_token_usage"`
				} `json:"info"`
			}
			if json.Unmarshal(rec.Payload, &event) != nil {
				return true
			}
			switch {
			case event.Type == "token_count" && event.Info != nil && event.Info.Total.Total > total.Total:
				total = event.Info.Total
				u.Turns++
			case event.Type == "task_complete":
				u.DurationMS += event.DurationMS
			}
		}
		return true
	})
	if err != nil {
		return cost.Usage{}, fmt.Errorf("codex usage: %w", err)
	}
	u.InputTokens = total.Input - total.Cached
	u.CacheRead, u.CacheWrite = total.Cached, total.CacheWrite
	u.OutputTokens, u.Reasoning = total.Output, total.Reasoning
	return u, nil
}
