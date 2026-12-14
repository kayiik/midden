package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyPlainStartTurnKeepsTransportTextPlain(t *testing.T) {
	app := newTestApp(t)
	storeTestModel(t, app, "http://127.0.0.1:9/v1", "")
	var transport string
	app.runtime = outcomeEngine{process: func(_ context.Context, _, _, text string) (string, error) {
		transport = text
		return "ok", nil
	}}
	session, err := app.NewSession("plain")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = app.StartTurn(session.ID, "Plain message."); err != nil {
		t.Fatal(err)
	}
	app.wg.Wait()
	if transport != "Plain message." {
		t.Fatalf("legacy transport text = %q", transport)
	}
	history, err := app.Session(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages) != 2 || history.Messages[0].Content != "Plain message." || len(history.Messages[0].Context) != 0 {
		t.Fatalf("legacy transcript changed: %+v", history.Messages)
	}
}

func TestTypedFileContextStaysSeparateFromCompaTransport(t *testing.T) {
	app, chat, gateway := chatApp(t)
	name := "context-note.txt"
	raw := []byte("A synthetic workspace file.\n")
	if err := os.WriteFile(filepath.Join(app.paths.Files, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	session, err := app.NewSession("typed file")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := app.StartTurnContext(context.Background(), session.ID, "Keep these exact words.", []TurnContext{{
		Kind: "file", Path: name, Digest: digest,
	}})
	if err != nil {
		t.Fatal(err)
	}
	frame := waitFrame(t, gateway)
	payload, _ := frame["payload"].(map[string]any)
	transport, _ := payload["content"].(string)
	if !strings.Contains(transport, "Midden transport context") ||
		!strings.Contains(transport, "workspace file: path=context-note.txt sha256="+digest) ||
		strings.Contains(transport, "client supplied prose") {
		t.Fatalf("neutral transport appendix missing: %q", transport)
	}
	history, err := app.Session(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages) != 1 || history.Messages[0].Content != "Keep these exact words." ||
		len(history.Messages[0].Context) != 1 || history.Messages[0].Context[0].Kind != "file" ||
		history.Messages[0].Context[0].Path != name || history.Messages[0].Context[0].Digest != digest {
		t.Fatalf("typed transcript context = %+v", history.Messages)
	}
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + session.ID, MessageID: turn,
		Payload: map[string]any{"Status": "completed", "FinalContent": "ok"}})
	app.wg.Wait()
}

func TestPinnedRecordKeepsItsOriginalWindowWhenOpeningAndSending(t *testing.T) {
	app := coreApp(t)
	for _, width := range []int{80, 800} {
		view := expectCore(t, app, "POST", "/api/core/views", map[string]any{
			"tool": "claude", "session": fixtureSession, "chars": width,
		}, 200)
		rows := list(t, view, "records")
		last := rows[len(rows)-1]
		ref := TurnContext{Kind: "record", View: view["view_id"].(string), Record: last["id"].(string)}
		if _, err := app.validateRecordContext(context.Background(), ref); err != nil {
			t.Errorf("failed to attach %s: %v", ref.Record, err)
		}
		page := expectCore(t, app, "POST", "/api/core/views/"+ref.View+"/context",
			map[string]any{"records": []string{ref.Record}, "exact": true}, 200)
		found := list(t, page, "records")
		if len(found) != 1 || found[0]["id"] != ref.Record || found[0]["text"] != last["text"] {
			t.Fatal("opening a result changed its source window")
		}
	}
}

func TestRealCoreTypedContextUsesValidatedSessionRecordsCollectionAndFile(t *testing.T) {
	app := coreApp(t)
	storeTestModel(t, app, "http://127.0.0.1:9/v1", "")
	view := expectCore(t, app, "POST", "/api/core/views", map[string]any{
		"tool": "claude", "session": fixtureSession, "limit": 10,
	}, 200)
	viewID, _ := view["view_id"].(string)
	records := list(t, view, "records")
	if viewID == "" || len(records) == 0 {
		t.Fatal("fixture view did not produce a pinned record")
	}
	recordID, _ := records[0]["id"].(string)
	collected := expectCore(t, app, "POST", "/api/core/collect", map[string]any{
		"views": []string{viewID}, "records": []string{recordID}, "out": "sources/inbound",
	}, 200)
	digest, _ := collected["records_digest"].(string)
	if digest == "" {
		t.Fatal("fixture collection has no records digest")
	}
	name := "inbound-note.txt"
	raw := []byte("Synthetic inbound file.\n")
	if err := os.WriteFile(filepath.Join(app.paths.Files, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	fileDigest := hex.EncodeToString(sum[:])

	var transport string
	app.runtime = outcomeEngine{process: func(_ context.Context, _, _, text string) (string, error) {
		transport = text
		return "ok", nil
	}}
	session, err := app.NewSession("all context types")
	if err != nil {
		t.Fatal(err)
	}
	contextRefs := []TurnContext{
		{Kind: "session", Tool: "claude", ID: fixtureSession},
		{Kind: "record", View: viewID, Record: recordID},
		{Kind: "collection", Path: "sources/inbound", Digest: digest},
		{Kind: "file", Path: name, Digest: fileDigest},
	}
	if _, err = app.StartTurnContext(context.Background(), session.ID, "The user message stays alone.", contextRefs); err != nil {
		t.Fatal(err)
	}
	app.wg.Wait()
	history, err := app.Session(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages) != 2 || history.Messages[0].Content != "The user message stays alone." ||
		len(history.Messages[0].Context) != 4 {
		t.Fatalf("context transcript: %+v", history.Messages)
	}
	if !strings.Contains(transport, "transport context") ||
		!strings.Contains(transport, "tool=claude id="+fixtureSession) ||
		!strings.Contains(transport, "view="+viewID) ||
		!strings.Contains(transport, "path=sources/inbound records_digest="+digest) ||
		!strings.Contains(transport, "path="+name+" sha256="+fileDigest) {
		t.Fatalf("transport appendix did not retain validated typed refs: %q", transport)
	}
}

func TestFirstTurnWithEvidenceCreatesAConversationOnlyOnAcceptance(t *testing.T) {
	app, chat, gate := chatApp(t)
	writeTestFile(t, filepath.Join(app.paths.Files, "note.txt"), "selected content")
	ref := TurnContext{Kind: "file", Path: "note.txt", Digest: strings.Repeat("0", 64)}
	send := func(status int) map[string]any {
		return expectCore(t, app, "POST", "/api/sessions/new/turn", map[string]any{"message": "Look at this.", "context": []TurnContext{ref}}, status)
	}
	count := len(app.Sessions())
	send(409)
	if len(app.Sessions()) != count {
		t.Fatal("stale selection created a blank conversation")
	}
	ref.Digest, _ = app.fileDigest(ref.Path)
	ack := send(202)
	sid, tid := ack["sessionId"].(string), ack["turnId"].(string)
	waitFrame(t, gate)
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + sid, MessageID: tid,
		Payload: map[string]any{"Status": "completed", "FinalContent": "Grounded answer."}})
	app.wg.Wait()
	s, _ := app.Session(sid)
	if len(app.Sessions()) != count+1 || s.Messages[0].Content != "Look at this." || s.Messages[0].Context[0] != ref || s.Messages[1].TurnID != tid {
		t.Fatal("first accepted selection was not bound to its own conversation")
	}
}

func TestInboundContextRejectsProseForeignAndStaleSelections(t *testing.T) {
	app := newTestApp(t)
	session, err := app.NewSession("reject context")
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/sessions/"+session.ID+"/turn",
			strings.NewReader(body))
		request = keyed(app, request)
		request.Header.Set("X-Midden-CSRF", app.csrf)
		response := httptest.NewRecorder()
		app.ServeHTTP(response, request)
		return response
	}

	if response := post(`{"message":"No client prose","context":[{"kind":"file","path":"notes.txt","digest":"0000000000000000000000000000000000000000000000000000000000000000","text":"malicious prose"}]}`); response.Code != 400 {
		t.Fatalf("client-supplied prose context status = %d, want 400: %s", response.Code, response.Body.String())
	}
	if response := post(`{"message":"Foreign","context":[{"kind":"file","path":"../outside.txt","digest":"0000000000000000000000000000000000000000000000000000000000000000"}]}`); response.Code != 400 {
		t.Fatalf("foreign file status = %d, want 400: %s", response.Code, response.Body.String())
	}
	if response := post(`{"message":"Cross-kind","context":[{"kind":"session","tool":"claude","id":"s","path":"outside.txt"}]}`); response.Code != 400 {
		t.Fatalf("cross-kind context status = %d, want 400: %s", response.Code, response.Body.String())
	}

	name := "stale.txt"
	if err := os.WriteFile(filepath.Join(app.paths.Files, name), []byte("current"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := strings.Repeat("0", 64)
	body, _ := json.Marshal(map[string]any{"message": "Stale", "context": []TurnContext{{Kind: "file", Path: name, Digest: stale}}})
	if response := post(string(body)); response.Code != 409 {
		t.Fatalf("stale file status = %d, want 409: %s", response.Code, response.Body.String())
	}

	refs := make([]TurnContext, maxTurnContexts+1)
	currentSum := sha256.Sum256([]byte("current"))
	for i := range refs {
		refs[i] = TurnContext{Kind: "file", Path: name, Digest: hex.EncodeToString(currentSum[:])}
	}
	body, _ = json.Marshal(map[string]any{"message": "Too many", "context": refs})
	if response := post(string(body)); response.Code != 400 {
		t.Fatalf("over-bounded context status = %d, want 400: %s", response.Code, response.Body.String())
	}
	history, err := app.Session(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Messages) != 0 {
		t.Fatalf("rejected context turns leaked into transcript: %+v", history.Messages)
	}
}
