package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type resultRef struct {
	Kind      string `json:"kind"`
	View      string `json:"view,omitempty"`
	Record    string `json:"record,omitempty"`
	Path      string `json:"path,omitempty"`
	Digest    string `json:"digest,omitempty"`
	EntryHash string `json:"entry_hash,omitempty"`
}

const maxRecordResults = 64

type referenceReport struct {
	ChatID  string      `json:"chat_id"`
	TurnID  string      `json:"turn_id"`
	Refs    []resultRef `json:"refs"`
	Clipped bool        `json:"clipped,omitempty"`
}

var pinnedViewID = regexp.MustCompile(`^v-[a-f0-9]{64}$`)
var artifactDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

// The pinned kernel's after_tool pairs arguments and result in one turn-scoped
// envelope. Its exec_end notification only reports timing and cannot do this.
func projectToolResult(params json.RawMessage) []byte {
	var hook struct {
		Tool      string
		Arguments struct {
			Path, To, Channel, Out, Collection string
			ChatID                             string `json:"chat_id"`
			Content                            *string
		}
		Context struct {
			Inbound struct {
				ChatID    string `json:"chat_id"`
				MessageID string `json:"message_id"`
			}
		}
		Result *struct {
			Body    string `json:"for_llm"`
			IsError bool   `json:"is_error"`
			Async   bool   `json:"async"`
			Media   []string
		}
	}
	if len(params) > 2<<20 || json.Unmarshal(params, &hook) != nil || hook.Result == nil || hook.Result.IsError || hook.Result.Async {
		return nil
	}
	in := hook.Context.Inbound
	if !strings.HasPrefix(in.ChatID, "web:") || len(in.ChatID) > 128 || in.MessageID == "" || len(in.MessageID) > 128 {
		return nil
	}
	report := referenceReport{ChatID: in.ChatID, TurnID: in.MessageID}
	switch hook.Tool {
	case "write_file", "edit_file", "append_file", "send_file":
		p := hook.Arguments.Path
		if p == "" || len(p) > 1024 || hook.Arguments.Channel != "" || hook.Arguments.To != "" || hook.Arguments.ChatID != "" {
			return nil
		}
		ref := resultRef{Kind: "file", Path: p}
		switch hook.Tool {
		case "write_file":
			if hook.Arguments.Content == nil || hook.Result.Body != "File written: "+p {
				return nil
			}
			// Compa writes the decoded content byte-for-byte. A later write to
			// the same path must not become this call's version.
			sum := sha256.Sum256([]byte(*hook.Arguments.Content))
			ref.Digest = hex.EncodeToString(sum[:])
		case "edit_file":
			// Compa can append a diff preview notice after the confirmation.
			line, _, _ := strings.Cut(hook.Result.Body, "\n")
			if line != "File edited: "+p {
				return nil
			}
		case "append_file":
			if hook.Result.Body != "Appended to "+p {
				return nil
			}
		case "send_file":
			if len(hook.Result.Media) == 0 || hook.Result.Media[0] == "" {
				return nil
			}
		}
		report.Refs = []resultRef{ref}
	case "mcp_midden-core_midden_read", "mcp_midden-core_midden_search", "mcp_midden-core_midden_collection_read", "mcp_midden-core_midden_collection_search":
		collection := strings.HasPrefix(hook.Tool, "mcp_midden-core_midden_collection_")
		if collection && (hook.Arguments.Collection == "" || len(hook.Arguments.Collection) > 1024) {
			return nil
		}
		var data struct {
			Records []json.RawMessage
		}
		if json.Unmarshal([]byte(hook.Result.Body), &data) != nil {
			return nil
		}
		for _, raw := range data.Records {
			var record struct {
				ID        string
				Reference struct {
					View   string `json:"view_id"`
					Digest string `json:"source_digest"`
				}
			}
			if json.Unmarshal(raw, &record) != nil || coreToken("record", record.ID) != nil || !collection && !pinnedViewID.MatchString(record.Reference.View) {
				continue
			}
			if len(report.Refs) == maxRecordResults {
				report.Clipped = true
				break
			}
			ref := resultRef{Kind: "record", View: record.Reference.View, Record: record.ID}
			if digest, ok := strings.CutPrefix(record.Reference.Digest, "sha256:"); ok && artifactDigest.MatchString(digest) {
				ref.Digest = record.Reference.Digest
			}
			if collection {
				if ref.Digest == "" {
					continue
				}
				ref.Path = hook.Arguments.Collection
				ref.EntryHash = entryHash(raw)
			}
			report.Refs = append(report.Refs, ref)
		}
	case "mcp_midden-core_midden_skill_bundle", "mcp_midden-core_midden_flow_bundle", "mcp_midden-core_midden_corpus_export",
		"mcp_midden-core_midden_context_pack", "mcp_midden-core_midden_replay", "mcp_midden-core_midden_video_plan":
		var data struct{ Path, Manifest, Metadata string }
		if json.Unmarshal([]byte(hook.Result.Body), &data) != nil || data.Path == "" || filepath.Clean(data.Path) != filepath.Clean(hook.Arguments.Out) {
			return nil
		}
		paths := []string{data.Path}
		switch hook.Tool {
		case "mcp_midden-core_midden_skill_bundle", "mcp_midden-core_midden_flow_bundle", "mcp_midden-core_midden_corpus_export":
			if data.Manifest == "" || filepath.Dir(data.Manifest) != filepath.Clean(data.Path) {
				return nil
			}
			paths = []string{data.Manifest}
		case "mcp_midden-core_midden_replay", "mcp_midden-core_midden_video_plan":
			if data.Metadata != data.Path+".replay.json" && data.Metadata != data.Path+".video.json" {
				return nil
			}
			paths = append(paths, data.Metadata)
		}
		for _, p := range paths {
			// MCP runs in the person's files folder; Compa file tools run one level up.
			if !filepath.IsAbs(p) {
				rel, err := coreRelative("output", p)
				if err != nil {
					return nil
				}
				p = "files/" + rel
			}
			report.Refs = append(report.Refs, resultRef{Kind: "file", Path: p})
		}
	case "mcp_midden-core_midden_collect":
		var data struct {
			Path   string
			Digest string `json:"records_digest"`
		}
		if json.Unmarshal([]byte(hook.Result.Body), &data) == nil && len(data.Path) <= 1024 && data.Path != "" &&
			strings.HasPrefix(data.Digest, "sha256:") && artifactDigest.MatchString(strings.TrimPrefix(data.Digest, "sha256:")) {
			report.Refs = []resultRef{{Kind: "collection", Path: data.Path, Digest: data.Digest}}
		}
	}
	if len(report.Refs) == 0 {
		return nil
	}
	body, _ := json.Marshal(report)
	return body
}

func (a *App) fileDigest(name string) (string, error) {
	path, err := a.path(name)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, (64<<20)+1))
	if err != nil || n > 64<<20 {
		return "", errors.New("file could not be fingerprinted within the preview limit")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (a *App) resultPath(base, candidate string) (string, error) {
	p := filepath.FromSlash(candidate)
	if !filepath.IsAbs(p) {
		if _, err := coreRelative("result", candidate); err != nil {
			return "", err
		}
		p = filepath.Join(base, p)
	}
	rel, err := filepath.Rel(a.paths.Files, p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("result is not in this workspace")
	}
	return coreRelative("result", filepath.ToSlash(rel))
}

func (a *App) confirmFile(candidate string) (resultRef, error) {
	name, err := a.resultPath(a.paths.Workspace, candidate)
	if err != nil {
		return resultRef{}, err
	}
	digest, err := a.fileDigest(name)
	return resultRef{Kind: "file", Path: name, Digest: digest}, err
}

func (a *App) checkResultFile(ref resultRef) error {
	current, err := a.fileDigest(ref.Path)
	if err != nil || current != ref.Digest {
		return errors.New("this file changed or is unavailable; open Files to inspect the current workspace")
	}
	return nil
}

func (a *App) checkResultCollection(ref resultRef) bool {
	if !strings.HasPrefix(ref.Digest, "sha256:") || !artifactDigest.MatchString(strings.TrimPrefix(ref.Digest, "sha256:")) {
		return false
	}
	name, err := a.path(filepath.ToSlash(filepath.Join(ref.Path, "manifest.json")))
	if err != nil {
		return false
	}
	raw, err := readBounded(name, 1<<20)
	var manifest struct {
		Schema string
		Digest string `json:"records_digest"`
	}
	return err == nil && json.Unmarshal(raw, &manifest) == nil && manifest.Schema == "midden.collection/v1" && manifest.Digest == ref.Digest
}

// Checking a remembered manifest identity is cheap at capture time. At handoff
// also ask Core whether the records and assets still match that manifest.
func (a *App) verifyResultCollection(ctx context.Context, ref resultRef) bool {
	path, err := coreRelative("collection", ref.Path)
	if err != nil || !a.checkResultCollection(ref) {
		return false
	}
	args := []string{"collection", "verify", path, "--json"}
	if a.validateCoreArgs(args) != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, coreRequestTimeout)
	defer cancel()
	out, err := a.runCore(ctx, args)
	var verdict struct{ Valid bool }
	return err == nil && !out.StdoutClipped && json.Unmarshal([]byte(out.Stdout), &verdict) == nil && verdict.Valid
}

func entryHash(raw json.RawMessage) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// A portable collection may have neither the original store nor a view cache.
// Core verifies the collection on read. Bind the exact returned row as well:
// a collection can contain the same record ID from multiple source versions.
func (a *App) resultEntry(ctx context.Context, ref resultRef) json.RawMessage {
	path, err := coreRelative("collection", ref.Path)
	args := []string{"collection", "read", path, "--record", ref.Record, "--json"}
	if err != nil || a.validateCoreArgs(args) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, coreRequestTimeout)
	defer cancel()
	out, err := a.runCore(ctx, args)
	var page struct{ Records []json.RawMessage }
	if err != nil || out.StdoutClipped || json.Unmarshal([]byte(out.Stdout), &page) != nil {
		return nil
	}
	for _, raw := range page.Records {
		if entryHash(raw) == ref.EntryHash {
			return raw
		}
	}
	return nil
}

func alreadyObserved(refs []resultRef, ref resultRef) bool {
	if ref.Kind != "file" {
		return slices.Contains(refs, ref)
	}
	// A later edit can restore earlier bytes. Compare only the last version.
	for i := len(refs) - 1; i >= 0; i-- {
		if refs[i].Kind == "file" && refs[i].Path == ref.Path {
			return refs[i].Digest == ref.Digest
		}
	}
	return false
}

func (a *App) observeReferences(report referenceReport) {
	sessionID, ok := strings.CutPrefix(report.ChatID, "web:")
	if !ok || len(report.Refs) > maxRecordResults {
		return
	}
	owns := func() bool {
		return a.active != nil && a.active.ID == report.TurnID && a.active.SessionID == sessionID && !a.active.stopping
	}
	a.mu.Lock()
	active := owns()
	a.mu.Unlock()
	if !active {
		return
	}
	var checked []resultRef
	for _, ref := range report.Refs {
		switch ref.Kind {
		case "file":
			r, err := a.confirmFile(ref.Path)
			if err == nil && (ref.Digest == "" || r.Digest == ref.Digest) {
				checked = append(checked, r)
			}
		case "record":
			if coreToken("record", ref.Record) != nil {
				continue
			}
			if ref.Path != "" {
				path, err := a.resultPath(a.paths.Files, ref.Path)
				if err != nil || !artifactDigest.MatchString(ref.EntryHash) {
					continue
				}
				ref.Path = path
			} else if !pinnedViewID.MatchString(ref.View) {
				continue
			}
			checked = append(checked, ref)
		case "collection":
			if path, err := a.resultPath(a.paths.Files, ref.Path); err == nil {
				r := resultRef{Kind: "collection", Path: path, Digest: ref.Digest}
				if a.checkResultCollection(r) {
					checked = append(checked, r)
				}
			}
		}
	}
	a.mu.Lock()
	if !owns() || len(checked) == 0 {
		a.mu.Unlock()
		return
	}
	outcomes := a.sessions[sessionID].Outcomes
	o := &outcomes[len(outcomes)-1]
	if o.TurnID != report.TurnID || o.Status != "running" {
		a.mu.Unlock()
		return
	}
	old := o.References
	next := slices.Clone(old)
	wasClipped := o.ResultsClipped
	o.ResultsClipped = wasClipped || report.Clipped
	records := 0
	for _, ref := range next {
		if ref.Kind == "record" {
			records++
		}
	}
	for _, r := range checked {
		// Keep indexes stable: a click on an earlier card cannot retarget it.
		if alreadyObserved(next, r) {
			continue
		}
		if len(next) >= maxRecordResults+8 || (r.Kind == "record" && records >= maxRecordResults) {
			o.ResultsClipped = true
			continue
		}
		if r.Kind == "record" {
			records++
		}
		next = append(next, r)
	}
	changed := len(next) != len(old) || wasClipped != o.ResultsClipped
	if changed {
		o.References = next
		if err := a.saveSessionsLocked(); err != nil {
			o.References, o.ResultsClipped, changed = old, wasClipped, false
		}
	}
	a.mu.Unlock()
	if changed {
		a.emit(Event{Type: "turn_results", SessionID: sessionID, TurnID: report.TurnID})
	}
}

func (a *App) serveResult(w http.ResponseWriter, r *http.Request, id string) {
	s, err := a.Session(id)
	index, parseErr := strconv.Atoi(r.URL.Query().Get("index"))
	if err == nil && parseErr == nil && index >= 0 {
		for _, out := range s.Outcomes {
			if out.TurnID != r.URL.Query().Get("turn") || index >= len(out.References) {
				continue
			}
			ref := out.References[index]
			available := false
			switch ref.Kind {
			case "record":
				if ref.Path == "" {
					available = pinnedViewID.MatchString(ref.View) && coreToken("record", ref.Record) == nil
				} else if entry := a.resultEntry(r.Context(), ref); entry != nil {
					respond(w, struct {
						resultRef
						Entry json.RawMessage `json:"entry"`
					}{ref, entry})
					return
				}
			case "file":
				available = artifactDigest.MatchString(ref.Digest) && a.checkResultFile(ref) == nil
			case "collection":
				available = a.verifyResultCollection(r.Context(), ref)
			}
			if !available {
				apiError(w, 409, "this result changed or is no longer available; inspect the current workspace separately")
				return
			}
			respond(w, ref)
			return
		}
	}
	apiError(w, 404, "this turn result is unavailable")
}
