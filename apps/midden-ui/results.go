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
	Kind   string `json:"kind"`
	View   string `json:"view,omitempty"`
	Record string `json:"record,omitempty"`
	Path   string `json:"path,omitempty"`
	Digest string `json:"digest,omitempty"`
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
			Path, To, Channel string
			ChatID            string `json:"chat_id"`
			Content           *string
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
	case "write_file", "send_file":
		p := hook.Arguments.Path
		if p == "" || len(p) > 1024 || hook.Arguments.Channel != "" || hook.Arguments.To != "" || hook.Arguments.ChatID != "" {
			return nil
		}
		ref := resultRef{Kind: "file", Path: p}
		if hook.Tool == "write_file" {
			if hook.Arguments.Content == nil || hook.Result.Body != "File written: "+p {
				return nil
			}
			// Compa writes the decoded content byte-for-byte. A later write to
			// the same path must not become this call's version.
			sum := sha256.Sum256([]byte(*hook.Arguments.Content))
			ref.Digest = hex.EncodeToString(sum[:])
		} else if len(hook.Result.Media) == 0 || hook.Result.Media[0] == "" {
			return nil
		}
		report.Refs = []resultRef{ref}
	case "mcp_midden-core_midden_read", "mcp_midden-core_midden_search", "mcp_midden-core_midden_collection_read", "mcp_midden-core_midden_collection_search":
		var data struct {
			Records []struct {
				ID        string
				Reference struct {
					View   string `json:"view_id"`
					Digest string `json:"source_digest"`
				}
			}
		}
		if json.Unmarshal([]byte(hook.Result.Body), &data) != nil {
			return nil
		}
		for _, record := range data.Records {
			if pinnedViewID.MatchString(record.Reference.View) && coreToken("record", record.ID) == nil {
				if len(report.Refs) == maxRecordResults {
					report.Clipped = true
					break
				}
				ref := resultRef{Kind: "record", View: record.Reference.View, Record: record.ID}
				if digest, ok := strings.CutPrefix(record.Reference.Digest, "sha256:"); ok && artifactDigest.MatchString(digest) {
					ref.Digest = record.Reference.Digest
				}
				report.Refs = append(report.Refs, ref)
			}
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
			if pinnedViewID.MatchString(ref.View) && coreToken("record", ref.Record) == nil {
				checked = append(checked, resultRef{Kind: "record", View: ref.View, Record: ref.Record, Digest: ref.Digest})
			}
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
		if slices.Contains(next, r) {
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
				available = pinnedViewID.MatchString(ref.View) && coreToken("record", ref.Record) == nil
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
