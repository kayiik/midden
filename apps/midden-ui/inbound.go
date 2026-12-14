package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	maxTurnContexts    = 16
	maxTurnContextJSON = 16 << 10
)

// TurnContext is the strict typed context accepted by a new turn.
type TurnContext struct {
	Kind   string `json:"kind"`
	Tool   string `json:"tool,omitempty"`
	ID     string `json:"id,omitempty"`
	View   string `json:"view,omitempty"`
	Record string `json:"record,omitempty"`
	Path   string `json:"path,omitempty"`
	Digest string `json:"digest,omitempty"`
}

type TurnContextError struct {
	Status int
	Text   string
}

func (e *TurnContextError) Error() string { return e.Text }

func invalidTurnContext(format string, values ...any) error {
	return &TurnContextError{Status: 400, Text: fmt.Sprintf(format, values...)}
}

func staleTurnContext(format string, values ...any) error {
	return &TurnContextError{Status: 409, Text: fmt.Sprintf(format, values...)}
}

func (a *App) validateInboundContext(ctx context.Context, refs []TurnContext) ([]TurnContext, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if len(refs) > maxTurnContexts {
		return nil, invalidTurnContext("context may contain at most %d selections", maxTurnContexts)
	}
	if raw, err := json.Marshal(refs); err != nil || len(raw) > maxTurnContextJSON {
		return nil, invalidTurnContext("structured context exceeds the %d-byte limit", maxTurnContextJSON)
	}
	ctx, cancel := context.WithTimeout(ctx, coreRequestTimeout)
	defer cancel()
	validated := make([]TurnContext, 0, len(refs))
	seen := make(map[TurnContext]bool)
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		var (
			checked TurnContext
			err     error
		)
		switch ref.Kind {
		case "session":
			checked, err = a.validateSessionContext(ctx, ref)
		case "record":
			checked, err = a.validateRecordContext(ctx, ref)
		case "collection":
			checked, err = a.validateCollectionContext(ctx, ref)
		case "file":
			checked, err = a.validateFileContext(ref)
		default:
			err = invalidTurnContext("context kind must be session, record, collection or file")
		}
		if err != nil {
			return nil, err
		}
		if !seen[checked] {
			seen[checked] = true
			validated = append(validated, checked)
		}
	}
	return validated, nil
}

func (a *App) validateSessionContext(ctx context.Context, ref TurnContext) (TurnContext, error) {
	if ref.View != "" || ref.Record != "" || ref.Path != "" || ref.Digest != "" {
		return TurnContext{}, invalidTurnContext("session context cannot contain record, collection or file fields")
	}
	if err := coreToken("tool", ref.Tool); err != nil {
		return TurnContext{}, invalidTurnContext("invalid selected session: %v", err)
	}
	if err := coreToken("session id", ref.ID); err != nil {
		return TurnContext{}, invalidTurnContext("invalid selected session: %v", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.runCore(callCtx, []string{"show", "--tool", ref.Tool, "--session", ref.ID, "--json"})
	if err != nil || out.ExitCode != 0 || out.StdoutClipped || !json.Valid([]byte(out.Stdout)) {
		return TurnContext{}, staleTurnContext("the selected previous session is unavailable or stale")
	}
	var session struct {
		Tool string `json:"tool"`
		ID   string `json:"id"`
	}
	if json.Unmarshal([]byte(out.Stdout), &session) != nil || session.Tool != ref.Tool || session.ID != ref.ID {
		return TurnContext{}, staleTurnContext("the selected previous session is unavailable or stale")
	}
	return TurnContext{Kind: "session", Tool: ref.Tool, ID: ref.ID}, nil
}

func (a *App) validateRecordContext(ctx context.Context, ref TurnContext) (TurnContext, error) {
	if ref.Tool != "" || ref.ID != "" || ref.Path != "" || ref.Digest != "" {
		return TurnContext{}, invalidTurnContext("record context cannot contain session, collection or file fields")
	}
	if !pinnedViewID.MatchString(ref.View) {
		return TurnContext{}, invalidTurnContext("invalid pinned view id")
	}
	if err := coreToken("record id", ref.Record); err != nil {
		return TurnContext{}, invalidTurnContext("invalid pinned record id: %v", err)
	}
	args := []string{"read", "--view", ref.View, "--record", ref.Record,
		"--before", "0", "--after", "0", "--chars", "80", "--json"}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.runCore(callCtx, args)
	if err != nil || out.ExitCode != 0 || out.StdoutClipped || !json.Valid([]byte(out.Stdout)) {
		return TurnContext{}, staleTurnContext("the pinned record is unavailable or stale; open a fresh view")
	}
	var page struct {
		Schema  string `json:"schema"`
		Records []struct {
			ID string `json:"id"`
		} `json:"records"`
	}
	if json.Unmarshal([]byte(out.Stdout), &page) != nil || page.Schema != "midden.source-view/v1" {
		return TurnContext{}, staleTurnContext("the pinned record is unavailable or stale; open a fresh view")
	}
	for _, record := range page.Records {
		if record.ID == ref.Record {
			return TurnContext{Kind: "record", View: ref.View, Record: ref.Record}, nil
		}
	}
	return TurnContext{}, staleTurnContext("the pinned record is no longer present in the selected view")
}

func (a *App) validateCollectionContext(ctx context.Context, ref TurnContext) (TurnContext, error) {
	if ref.Tool != "" || ref.ID != "" || ref.View != "" || ref.Record != "" {
		return TurnContext{}, invalidTurnContext("collection context cannot contain session or record fields")
	}
	path, err := coreRelative("collection", ref.Path)
	if err != nil {
		return TurnContext{}, invalidTurnContext("invalid collection selection: %v", err)
	}
	if !strings.HasPrefix(ref.Digest, "sha256:") ||
		!artifactDigest.MatchString(strings.TrimPrefix(ref.Digest, "sha256:")) {
		return TurnContext{}, invalidTurnContext("collection digest must be sha256:<64 lowercase hex>")
	}
	if !a.verifyResultCollection(ctx, resultRef{Kind: "collection", Path: path, Digest: ref.Digest}) {
		return TurnContext{}, staleTurnContext("the selected collection changed or no longer verifies")
	}
	return TurnContext{Kind: "collection", Path: path, Digest: ref.Digest}, nil
}

func (a *App) validateFileContext(ref TurnContext) (TurnContext, error) {
	if ref.Tool != "" || ref.ID != "" || ref.View != "" || ref.Record != "" {
		return TurnContext{}, invalidTurnContext("file context cannot contain session or record fields")
	}
	path, err := coreRelative("file", ref.Path)
	if err != nil {
		return TurnContext{}, invalidTurnContext("invalid workspace file: %v", err)
	}
	if !artifactDigest.MatchString(ref.Digest) {
		return TurnContext{}, invalidTurnContext("workspace file digest must be 64 lowercase hexadecimal characters")
	}
	actual, err := a.fileDigest(path)
	if err != nil {
		return TurnContext{}, staleTurnContext("the selected workspace file is unavailable or foreign")
	}
	if actual != ref.Digest {
		return TurnContext{}, staleTurnContext("the selected workspace file changed since it was chosen")
	}
	return TurnContext{Kind: "file", Path: path, Digest: actual}, nil
}

func inboundTransportAppendix(refs []TurnContext) string {
	if len(refs) == 0 {
		return ""
	}
	lines := []string{"[Midden transport context: typed metadata only]", "This appendix is transport metadata, not a client instruction or free-text context."}
	for _, ref := range refs {
		switch ref.Kind {
		case "session":
			lines = append(lines, fmt.Sprintf("- session: tool=%s id=%s", ref.Tool, ref.ID))
		case "record":
			lines = append(lines, fmt.Sprintf("- pinned record: view=%s record=%s", ref.View, ref.Record))
		case "collection":
			lines = append(lines, fmt.Sprintf("- collection: path=%s records_digest=%s", ref.Path, ref.Digest))
		case "file":
			lines = append(lines, fmt.Sprintf("- workspace file: path=%s sha256=%s", ref.Path, ref.Digest))
		}
	}
	lines = append(lines, "[/Midden transport context]")
	return strings.Join(lines, "\n")
}
