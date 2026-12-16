package adapter

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/assay"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/cost"
	"github.com/kayiik/midden/internal/harness"
)

// JSONLAdapter is a generic, config-driven adapter for any AI CLI harness that
// stores one JSONL transcript per session under a directory tree (such as
// Claude Code, Codex CLI, or any user-configured jsonl-tree harness profile).
type JSONLAdapter struct {
	Profile *harness.Profile
	Root    string
}

// NewJSONLAdapter constructs a config-driven JSONL adapter for profile.
// An empty root defaults to profile.ResolveDefaultRoot().
func NewJSONLAdapter(profile *harness.Profile, root string) *JSONLAdapter {
	if root == "" && profile != nil {
		root = profile.ResolveDefaultRoot()
	}
	return &JSONLAdapter{Profile: profile, Root: root}
}

func (j *JSONLAdapter) Tool() core.Tool {
	return core.Tool(j.Profile.Tool)
}

func (j *JSONLAdapter) sessionsDir() string {
	sub := strings.TrimSpace(j.Profile.Discovery.SessionsSubdir)
	if sub == "" {
		return j.Root
	}
	return filepath.Join(j.Root, filepath.FromSlash(sub))
}

func (j *JSONLAdapter) Available() bool {
	fi, err := os.Stat(j.sessionsDir())
	return err == nil && fi.IsDir()
}

func (j *JSONLAdapter) Footprint() int64 { return dirSize(j.Root) }

func (j *JSONLAdapter) ResumeCmd(s core.Session, instruction string) string {
	quoted := ""
	if instruction != "" {
		quoted = shellQuote(instruction)
	}
	return j.Profile.FormatResume(s.SessionKey().ID, quoted)
}

func (j *JSONLAdapter) ReadAssets(s core.Session, boundary assay.SourceView, digest string, records []int64) (AssetRead, error) {
	if s.Tool != j.Tool() || s.TranscriptPath == "" {
		return AssetRead{}, fmt.Errorf("asset source is not a %s transcript", j.Profile.Tool)
	}
	return readFileAssets(s, j.Root, boundary, digest, records)
}

func (j *JSONLAdapter) Sessions(sc core.Scope) ([]core.Session, error) {
	p := j.Profile
	var live map[string]*core.Live
	if p.Discovery.LiveMarkersSubdir != "" {
		live = j.liveMap()
	}
	cutoff := sc.Since()
	root := j.sessionsDir()
	rootLabel := strings.TrimSpace(p.Discovery.SessionsSubdir)
	if rootLabel == "" {
		rootLabel = "sessions"
	}
	if fi, err := os.Lstat(root); err != nil {
		return nil, fmt.Errorf("%s %s: %w", p.Tool, rootLabel, err)
	} else if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("%s %s link: %w", p.Tool, rootLabel, err)
		}
		if filepath.Clean(resolved) == filepath.Clean(root) {
			return nil, fmt.Errorf("%s %s link could not be safely resolved", p.Tool, rootLabel)
		}
		root = resolved
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", p.Tool, rootLabel, err)
		}
		return nil, fmt.Errorf("%s %s is not a directory", p.Tool, rootLabel)
	}

	excludeDirs := toSet(p.Discovery.ExcludeDirs)
	excludeIDs := toSet(p.Discovery.ExcludeIDs)
	fileExt := p.Discovery.FileExt
	if fileExt == "" {
		fileExt = ".jsonl"
	}

	read, problems := 0, 0
	readable := false
	var candidates []core.Session
	pathsPerID := map[string]int{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			problems++
			return nil
		}
		if d.IsDir() {
			if excludeDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			problems++
			return nil
		}

		id, ok := j.sessionIDFromFilename(d.Name(), fileExt, excludeIDs)
		if !ok || (!sc.WantsID(id) && !sc.WantsID(core.NewSessionKey(j.Tool(), id, path).QualifiedID())) {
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
		// Count before time, noise and workspace filters: narrowing a list
		// must not turn an exact source handle back into an ambiguous ID.
		pathsPerID[id]++
		updated := fi.ModTime()
		if !cutoff.IsZero() && updated.Before(cutoff) {
			return nil
		}

		var peeked jsonlPeek
		if e, hit := cachedPeek(path, fi.Size(), updated); hit {
			peeked = jsonlPeek{
				cwd:     e.Cwd,
				title:   e.Title,
				created: e.Created,
				turns:   e.Turns,
				version: e.Version,
				noise:   e.Noise,
			}
			if peeked.version == "" && p.Records.MetaType != "" {
				peeked.version = j.peek(path).version
			}
		} else {
			read++
			reportProgress(fmt.Sprintf("reading %s transcript %d (%s)", p.Tool, read, byteCount(fi.Size())))
			peeked = j.peek(path)
			noiseTurns := peeked.turns
			if !p.Records.CountFullTurns {
				noiseTurns = 2
			}
			peeked.noise = peeked.subagent || core.IsNoise(peeked.title, filepath.Clean(peeked.cwd), noiseTurns)
		}
		if peeked.cwd == "" {
			problems++
			return nil
		}

		version := peeked.version
		if version == "" {
			version = transcriptVersionWithPaths(path, p.Records.VersionPaths)
		}

		s := core.Session{
			Tool:           j.Tool(),
			ID:             id,
			Dir:            filepath.Clean(peeked.cwd),
			Title:          core.CleanTitle(peeked.title),
			Created:        peeked.created,
			Updated:        updated,
			Turns:          peeked.turns,
			Bytes:          fi.Size(),
			Version:        version,
			Noise:          peeked.noise,
			TranscriptPath: path,
		}
		if s.Created.IsZero() {
			s.Created = updated
		}
		if live != nil {
			if l, ok := live[id]; ok {
				s.Live = l
			}
		}
		readable = true
		candidates = append(candidates, s)
		return nil
	})
	out := candidates[:0]
	for _, s := range candidates {
		if pathsPerID[s.ID] > 1 || !sc.WantsID(s.ID) || strings.HasPrefix(sc.IDPrefix, s.ID+"~") {
			key := s.SessionKey()
			s.Key = key.Fingerprint()
			s.ID = key.QualifiedID()
		}
		if sc.Match(s) {
			out = append(out, s)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Tool, err)
	}
	if problems > 0 {
		if !readable {
			return out, fmt.Errorf("%s: no readable sessions; skipped %d unreadable or unidentifiable transcript(s)", p.Tool, problems)
		}
		return out, fmt.Errorf("%s: skipped %d unreadable or unidentifiable transcript(s); %w", p.Tool, problems, ErrPartialRead)
	}
	return out, nil
}

func (j *JSONLAdapter) sessionIDFromFilename(name, ext string, excludeIDs map[string]bool) (string, bool) {
	p := j.Profile
	if re := p.FilenameIDRegex(); re != nil {
		m := re.FindStringSubmatch(name)
		if len(m) < 2 {
			return "", false
		}
		return m[1], true
	}
	if filepath.Ext(name) != ext {
		return "", false
	}
	id := strings.TrimSuffix(name, ext)
	if excludeIDs[id] {
		return "", false
	}
	for _, prefix := range p.Discovery.ExcludeIDPrefixes {
		if prefix != "" && strings.HasPrefix(id, prefix) {
			return "", false
		}
	}
	return id, true
}

func (j *JSONLAdapter) transcriptFor(sessionID string) (string, error) {
	p := j.Profile
	if re := p.SessionIDRegex(); re != nil && p.Discovery.TranscriptGlob != "" && !strings.Contains(sessionID, "~") {
		if !re.MatchString(sessionID) {
			return "", fmt.Errorf("%s session %s not found", p.Tool, sessionID)
		}
		rel := strings.ReplaceAll(p.Discovery.TranscriptGlob, "{{id}}", sessionID)
		matches, err := filepath.Glob(filepath.Join(j.sessionsDir(), filepath.FromSlash(rel)))
		if err != nil || len(matches) != 1 {
			return "", fmt.Errorf("%s session %s not found", p.Tool, sessionID)
		}
		return matches[0], nil
	}
	sessions, err := j.Sessions(coreScopeForID(sessionID))
	if err != nil {
		return "", err
	}
	for _, s := range sessions {
		if s.ID == sessionID {
			return s.TranscriptPath, nil
		}
	}
	return "", fmt.Errorf("%s session %s not found", p.Tool, sessionID)
}

type jsonlPeek struct {
	cwd, title, version string
	created             time.Time
	turns               int
	subagent, noise     bool
}

func (j *JSONLAdapter) peek(path string) jsonlPeek {
	f, err := os.Open(path)
	if err != nil {
		return jsonlPeek{}
	}
	defer f.Close()

	p := j.Profile
	rc := p.Records
	limit := rc.PeekLines
	if limit <= 0 {
		limit = peekLines
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)

	var (
		out        jsonlPeek
		summary    string
		firstUser  string
		firstGiven string
		metaSeen   bool
	)

	for i := 0; sc.Scan(); i++ {
		if !rc.CountFullTurns && i >= limit {
			break
		}
		line := sc.Bytes()
		var obj map[string]any
		if json.Unmarshal(line, &obj) != nil {
			continue
		}
		recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
		kind := recordKindFromObj(obj, rc, recType)

		if i < limit {
			if rc.MetaType != "" {
				if recType == rc.MetaType && (!rc.MetaFirstOnly || !metaSeen) {
					metaSeen = true
					out.cwd = harness.PathString(obj, rc.CwdPath)
					out.version = strings.TrimSpace(firstPathString(obj, rc.VersionPaths))
					if ts := harness.PathString(obj, rc.MetaTimestampPath); ts != "" {
						out.created = parseISO(ts)
					}
					if out.created.IsZero() {
						out.created = parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp")))
					}
					out.subagent = harness.PathExists(obj, rc.SubagentPath)
				}
			} else {
				if out.cwd == "" && rc.CwdPath != "" {
					out.cwd = harness.PathString(obj, rc.CwdPath)
				}
				if out.created.IsZero() {
					out.created = parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp")))
				}
				if out.version == "" {
					out.version = strings.TrimSpace(firstPathString(obj, rc.VersionPaths))
				}
				if summary == "" && rc.SummaryType != "" && recType == rc.SummaryType {
					summary = harness.PathString(obj, rc.SummaryPath)
				}
				if !out.subagent && rc.SubagentPath != "" && harness.PathExists(obj, rc.SubagentPath) {
					out.subagent = true
				}
			}
		}

		role, text, isTurn, injected := j.inspectTurn(obj, kind)
		if isTurn {
			if injected {
				if i < limit && role == "user" && firstGiven == "" && strings.TrimSpace(text) != "" {
					firstGiven = text
				}
			} else {
				if rc.CountFullTurns {
					out.turns++
				}
				if i < limit && firstUser == "" && role == "user" {
					firstUser = text
					if !rc.CountFullTurns && (rc.MetaType == "" || metaSeen) && rc.SummaryType == "" {
						break
					}
				}
			}
		}
	}

	switch {
	case summary != "":
		out.title = summary
	case firstUser != "":
		out.title = firstUser
	default:
		out.title = firstGiven
	}
	return out
}

// inspectTurn classifies a JSON record as a conversational turn or injected
// message using only the profile's declarative RecordsConfig.
func (j *JSONLAdapter) inspectTurn(obj map[string]any, kind string) (role, text string, isTurn, injected bool) {
	rc := j.Profile.Records
	if !containsString(rc.TurnTypes, kind) {
		return "", "", false, false
	}
	role = harness.PathString(obj, rc.RolePath)
	if role == "" && (kind == "user" || kind == "assistant") {
		role = kind
	}
	text = harness.ExtractText(obj, rc.TextPaths, rc.TextBlockTypes)
	if strings.TrimSpace(text) == "" {
		return role, "", false, false
	}
	for _, prefix := range rc.SkipTextPrefixes {
		if prefix != "" && strings.HasPrefix(text, prefix) {
			return role, "", false, false
		}
	}
	if containsString(rc.InjectedRoles, role) {
		return role, text, true, true
	}
	if role == "user" {
		opening := strings.TrimSpace(text)
		for _, prefix := range rc.InjectedUserPrefixes {
			if prefix != "" && strings.HasPrefix(opening, prefix) {
				return role, text, true, true
			}
		}
		for _, re := range j.Profile.InjectedUserRes() {
			if re.MatchString(opening) {
				return role, text, true, true
			}
		}
	}
	if len(rc.TurnRoles) > 0 && !containsString(rc.TurnRoles, role) {
		return role, "", false, false
	}
	return role, text, true, false
}

// Harvest streams conversational turns from a JSONL transcript.
func (j *JSONLAdapter) Harvest(s core.Session, maxTurns int) (core.Harvest, error) {
	col := newCollector(maxTurns)
	rc := j.Profile.Records
	idx := 0
	err := eachLine(s.TranscriptPath, func(line []byte) bool {
		var obj map[string]any
		if json.Unmarshal(line, &obj) != nil {
			return true
		}
		recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
		kind := recordKindFromObj(obj, rc, recType)
		role, text, isTurn, injected := j.inspectTurn(obj, kind)
		if !isTurn || injected {
			return true
		}
		idx++
		ts := parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp")))
		col.add(core.Turn{Index: idx, Role: role, Text: text, Time: ts})
		return true
	})
	if err != nil {
		return core.Harvest{}, err
	}
	return col.result(), nil
}

// Assay classifies all records in a transcript without loading it into memory.
func (j *JSONLAdapter) Assay(s core.Session, maxCandidates int) (*assay.Manifest, error) {
	return j.scanEvidence(s, assay.NewScanner(s.ID, j.Profile.Tool, maxCandidates))
}

// ReadEvidence reads selected records from a pinned file prefix view.
func (j *JSONLAdapter) ReadEvidence(s core.Session, selection assay.Selection) (*assay.Manifest, error) {
	return j.scanEvidence(s, assay.NewEvidenceScanner(s.ID, j.Profile.Tool, selection))
}

func (j *JSONLAdapter) scanEvidence(s core.Session, sc *assay.Scanner) (*assay.Manifest, error) {
	rc := j.Profile.Records
	start := time.Now()
	m, err := readFileView(s.TranscriptPath, sc, func(line []byte) bool {
		var obj map[string]any
		if json.Unmarshal(line, &obj) != nil {
			sc.Observe("unparsed", "", line, time.Time{})
			return true
		}
		recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
		kind := recordKindFromObj(obj, rc, recType)
		ts := parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp")))

		role := harness.PathString(obj, rc.RolePath)
		if containsString(rc.ToolOutputKinds, kind) {
			sc.Observe(kind, "tool", line, ts)
			return true
		}
		extracted := ""
		if containsString(rc.TurnTypes, kind) {
			turnRole, turnText, isTurn, injected := j.inspectTurn(obj, kind)
			if isTurn && injected && rc.InjectedKind != "" {
				sc.Observe(rc.InjectedKind, "", line, ts)
				return true
			}
			if turnRole != "" {
				role = turnRole
			}
			if isTurn {
				extracted = turnText
			}
		} else {
			extracted = harness.ExtractText(obj, rc.TextPaths, rc.TextBlockTypes)
		}
		sc.ObserveWithText(kind, role, line, ts, extracted)
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("assay %s: %w", j.Profile.Tool, err)
	}
	m.Title = s.Title
	m.Elapsed = time.Since(start)
	return m, nil
}

// Usage aggregates recorded token consumption using the profile's UsageConfig.
func (j *JSONLAdapter) Usage(sessionID string) (cost.Usage, error) {
	path, err := j.transcriptFor(sessionID)
	if err != nil {
		return cost.Usage{}, err
	}
	uc := j.Profile.Usage
	rc := j.Profile.Records
	var u cost.Usage

	switch uc.Mode {
	case "cumulative":
		var totalIn, totalCached, totalCacheWrite, totalOut, totalReasoning, totalSum int64
		err = eachLine(path, func(line []byte) bool {
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil {
				return true
			}
			recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
			kind := recordKindFromObj(obj, rc, recType)
			if uc.ModelRecordType != "" && (recType == uc.ModelRecordType || kind == uc.ModelRecordType) {
				if model := harness.PathString(obj, uc.ModelPath); model != "" {
					u.Model = model
				}
			}
			if uc.DurationType != "" && (recType == uc.DurationType || kind == uc.DurationType) {
				u.DurationMS += harness.PathInt64(obj, uc.DurationPath)
			}
			if uc.CumulativeType != "" && (recType == uc.CumulativeType || kind == uc.CumulativeType) {
				um := harness.PathMap(obj, uc.CumulativePath)
				if um == nil {
					return true
				}
				sum := harness.PathInt64(um, uc.TotalTokens)
				if sum > totalSum {
					totalSum = sum
					totalIn = harness.PathInt64(um, uc.InputTokens)
					totalCached = harness.PathInt64(um, uc.CacheReadTokens)
					totalCacheWrite = harness.PathInt64(um, uc.CacheWriteTokens)
					totalOut = harness.PathInt64(um, uc.OutputTokens)
					totalReasoning = harness.PathInt64(um, uc.ReasoningTokens)
					u.Turns++
				}
			}
			return true
		})
		if err != nil {
			return cost.Usage{}, fmt.Errorf("%s usage: %w", j.Profile.Tool, err)
		}
		if uc.SubtractCachedFromIn {
			u.InputTokens = totalIn - totalCached
		} else {
			u.InputTokens = totalIn
		}
		u.CacheRead = totalCached
		u.CacheWrite = totalCacheWrite
		u.OutputTokens = totalOut
		u.Reasoning = totalReasoning
		return u, nil

	default: // "per-record"
		err = eachLine(path, func(line []byte) bool {
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil {
				return true
			}
			um := harness.PathMap(obj, uc.UsagePath)
			if um == nil {
				return true
			}
			in := harness.PathInt64(um, uc.InputTokens)
			outTok := harness.PathInt64(um, uc.OutputTokens)
			cr := harness.PathInt64(um, uc.CacheReadTokens)
			cw := harness.PathInt64(um, uc.CacheWriteTokens)
			reas := harness.PathInt64(um, uc.ReasoningTokens)
			if in == 0 && outTok == 0 && cr == 0 && cw == 0 && reas == 0 {
				return true
			}
			u.Turns++
			if uc.SubtractCachedFromIn {
				u.InputTokens += max(in-cr, 0)
			} else {
				u.InputTokens += in
			}
			u.OutputTokens += outTok
			u.CacheRead += cr
			u.CacheWrite += cw
			u.Reasoning += reas
			if model := harness.PathString(obj, uc.ModelPath); model != "" {
				u.Model = model
			}
			return true
		})
		if err != nil {
			return cost.Usage{}, fmt.Errorf("%s usage: %w", j.Profile.Tool, err)
		}
		return u, nil
	}
}

// UsageEvents returns timestamped per-call usage events using UsageConfig.
func (j *JSONLAdapter) UsageEvents(s core.Session) ([]cost.Event, error) {
	uc := j.Profile.Usage
	rc := j.Profile.Records
	result := []cost.Event{}
	fallback := []cost.Event{}
	model := ""
	index := 0

	switch uc.Mode {
	case "cumulative":
		var prevIn, prevCached, prevCacheWrite, prevOut, prevReasoning, prevTotal int64
		err := eachLine(s.TranscriptPath, func(line []byte) bool {
			index++
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil {
				return true
			}
			recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
			kind := recordKindFromObj(obj, rc, recType)
			if uc.ModelRecordType != "" && (recType == uc.ModelRecordType || kind == uc.ModelRecordType) {
				model = harness.PathString(obj, uc.ModelPath)
				return true
			}
			ts := parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp")))
			id := fmt.Sprintf("record-%d", index)
			var in, cached, cacheWrite, outTok, reasoning int64
			direct := false

			if uc.DirectEventType != "" && (recType == uc.DirectEventType || kind == uc.DirectEventType) {
				um := harness.PathMap(obj, uc.DirectUsagePath)
				if um == nil {
					return true
				}
				direct = true
				if eid := harness.PathString(obj, uc.EventIDPath); eid != "" {
					id = eid
				}
				in = harness.PathInt64(um, uc.InputTokens)
				cached = harness.PathInt64(um, uc.CacheReadTokens)
				cacheWrite = harness.PathInt64(um, uc.CacheWriteTokens)
				outTok = harness.PathInt64(um, uc.OutputTokens)
				reasoning = harness.PathInt64(um, uc.ReasoningTokens)
			} else if uc.CumulativeType != "" && (recType == uc.CumulativeType || kind == uc.CumulativeType) {
				um := harness.PathMap(obj, uc.CumulativePath)
				if um == nil {
					return true
				}
				curTotal := harness.PathInt64(um, uc.TotalTokens)
				if curTotal == prevTotal {
					return true
				}
				curIn := harness.PathInt64(um, uc.InputTokens)
				curCached := harness.PathInt64(um, uc.CacheReadTokens)
				curCW := harness.PathInt64(um, uc.CacheWriteTokens)
				curOut := harness.PathInt64(um, uc.OutputTokens)
				curReas := harness.PathInt64(um, uc.ReasoningTokens)
				if curTotal > prevTotal {
					in = curIn - prevIn
					cached = curCached - prevCached
					cacheWrite = curCW - prevCacheWrite
					outTok = curOut - prevOut
					reasoning = curReas - prevReasoning
				} else {
					in, cached, cacheWrite, outTok, reasoning = curIn, curCached, curCW, curOut, curReas
				}
				prevIn, prevCached, prevCacheWrite, prevOut, prevReasoning, prevTotal = curIn, curCached, curCW, curOut, curReas, curTotal
			} else {
				return true
			}

			effIn := in
			if uc.SubtractCachedFromIn {
				effIn = max(in-cached, 0)
			}
			ev := cost.Event{
				ID:           id,
				At:           ts,
				Model:        model,
				InputTokens:  max(effIn, 0),
				CacheRead:    max(cached, 0),
				CacheWrite:   max(cacheWrite, 0),
				OutputTokens: max(outTok, 0),
				Reasoning:    max(reasoning, 0),
			}
			if direct {
				result = append(result, ev)
			} else {
				fallback = append(fallback, ev)
			}
			return true
		})
		if len(result) == 0 {
			result = fallback
		}
		return result, err

	default: // "per-record"
		err := eachLine(s.TranscriptPath, func(line []byte) bool {
			index++
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil {
				return true
			}
			recType := harness.PathString(obj, defaultPath(rc.TypePath, "type"))
			kind := recordKindFromObj(obj, rc, recType)
			if uc.RecordType != "" && recType != uc.RecordType && kind != uc.RecordType {
				return true
			}
			um := harness.PathMap(obj, uc.UsagePath)
			if um == nil {
				return true
			}
			id := harness.PathString(obj, uc.EventIDPath)
			if id == "" {
				id = fmt.Sprintf("record-%d", index)
			}
			in := harness.PathInt64(um, uc.InputTokens)
			cr := harness.PathInt64(um, uc.CacheReadTokens)
			effIn := in
			if uc.SubtractCachedFromIn {
				effIn = max(in-cr, 0)
			}
			result = append(result, cost.Event{
				ID:           id,
				At:           parseISO(harness.PathString(obj, defaultPath(rc.TimestampPath, "timestamp"))),
				Model:        harness.PathString(obj, uc.ModelPath),
				InputTokens:  effIn,
				OutputTokens: harness.PathInt64(um, uc.OutputTokens),
				CacheRead:    cr,
				CacheWrite:   harness.PathInt64(um, uc.CacheWriteTokens),
				Reasoning:    harness.PathInt64(um, uc.ReasoningTokens),
			})
			return true
		})
		return result, err
	}
}

// liveMap reads PID-named session marker JSON files when configured by the profile.
func (j *JSONLAdapter) liveMap() map[string]*core.Live {
	out := map[string]*core.Live{}
	sub := strings.TrimSpace(j.Profile.Discovery.LiveMarkersSubdir)
	if sub == "" {
		return out
	}
	dir := filepath.Join(j.Root, filepath.FromSlash(sub))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var m struct {
			PID       int    `json:"pid"`
			SessionID string `json:"sessionId"`
			Status    string `json:"status"`
			Name      string `json:"name"`
		}
		if json.Unmarshal(b, &m) != nil || m.SessionID == "" || m.PID == 0 {
			continue
		}
		var written time.Time
		if fi, err := e.Info(); err == nil {
			written = fi.ModTime()
		}
		if !processAliveSince(m.PID, written) {
			continue
		}
		out[m.SessionID] = &core.Live{PID: m.PID, Status: m.Status, Name: m.Name}
	}
	return out
}

func recordKindFromObj(obj map[string]any, rc harness.RecordsConfig, recType string) string {
	if rc.SubtypePath == "" {
		return recType
	}
	if sub := harness.PathString(obj, rc.SubtypePath); sub != "" {
		return recType + "." + sub
	}
	return recType
}

func defaultPath(p, fallback string) string {
	if p == "" {
		return fallback
	}
	return p
}

func firstPathString(obj map[string]any, paths []string) string {
	for _, p := range paths {
		if s := harness.PathString(obj, p); s != "" {
			return s
		}
	}
	return ""
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func toSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}
