package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// askFrame is the kernel's question.create for questions in session.
func askFrame(session, id string, questions []map[string]any) map[string]any {
	return map[string]any{"type": "question.create", "session_id": session, "payload": map[string]any{
		"question_id": id, "expires_at": time.Date(2026, 10, 14, 9, 30, 0, 0, time.UTC).UnixMilli(), "questions": questions}}
}

func resolvedFrame(session, id, outcome string) map[string]any {
	return map[string]any{"type": "question.resolved", "session_id": session, "payload": map[string]any{"question_id": id, "outcome": outcome}}
}

var (
	audienceQuestion = map[string]any{"header": "Audience", "question": "Who is the article for?", "options": []any{
		map[string]any{"label": "Developers", "description": "People who build with it", "recommended": true},
		map[string]any{"label": "Managers", "description": "People who decide on it"}}}
	lengthQuestion = map[string]any{"header": "Sections", "question": "Which sections should it have?", "multiple": true, "options": []any{
		map[string]any{"label": "Setup", "description": "How to install it"},
		map[string]any{"label": "Results", "description": "What it found"},
		map[string]any{"label": "Costs", "description": "What it cost"}}}
)

// answerAsync answers a question the way the page does, and reports the
// result once the kernel took it or refused it.
func answerAsync(app *App, id string, answers []questionAnswer, cancel bool) chan error {
	done := make(chan error, 1)
	go func() { done <- app.AnswerQuestion(context.Background(), id, answers, cancel) }()
	return done
}

func refusal(t *testing.T, err error, status int, words string) {
	t.Helper()
	var refused questionRefusal
	if !errors.As(err, &refused) || refused.status != status || !strings.Contains(refused.text, words) {
		t.Fatalf("refusal = %v, want %d with %q", err, status, words)
	}
}

// The assistant's questions show in their conversation, the person's answers
// go back on the turn's socket, and the reply keeps what was asked and
// answered.
func TestQuestionsShowInTheirConversationAndTheAnswersGoBack(t *testing.T) {
	app, chat, gateway := chatApp(t)
	events := watchEvents(app)
	s, _ := app.NewSession("questions")
	turnID, err := app.StartTurn(s.ID, "write an article")
	if err != nil {
		t.Fatal(err)
	}
	waitFrame(t, gateway)
	conn := <-gateway.conns
	if err := conn.WriteJSON(askFrame(s.ID, "q-1", []map[string]any{audienceQuestion, lengthQuestion})); err != nil {
		t.Fatal(err)
	}
	asked := waitEvent(t, events, func(e Event) bool { return e.Type == "question" })
	if asked.QuestionID != "q-1" || asked.SessionID != s.ID || asked.TurnID != turnID || len(asked.Questions) != 2 ||
		asked.Questions[0].Options[0].Label != "Developers" || !asked.Questions[0].Options[0].Recommended ||
		!asked.Questions[1].Multiple || asked.ExpiresAt != "2026-10-14T09:30:00Z" {
		t.Fatalf("question event = %+v", asked)
	}
	if session, _ := app.Session(s.ID); len(session.Questions) != 1 || session.Questions[0].QuestionID != "q-1" ||
		session.Questions[0].TurnID != turnID {
		t.Fatalf("the conversation's waiting questions = %+v", session.Questions)
	}
	// What doesn't fit the questions is refused before it reaches the kernel.
	for _, wrong := range []struct {
		answers []questionAnswer
		words   string
	}{
		{[]questionAnswer{{Selected: []string{"Developers"}}}, "each of the 2 questions"},
		{[]questionAnswer{{Selected: []string{"Engineers"}}, {Text: "all"}}, `no option "Engineers"`},
		{[]questionAnswer{{Selected: []string{"Developers", "Managers"}}, {Text: "all"}}, "takes one option"},
		{[]questionAnswer{{Selected: []string{"Developers"}}, {Text: "  "}}, "question 2 has no answer"},
		{[]questionAnswer{{Text: strings.Repeat("a", questionAnswerLimit+1)}, {Text: "all"}}, "too long"},
	} {
		refusal(t, app.AnswerQuestion(context.Background(), "q-1", wrong.answers, false), http.StatusBadRequest, wrong.words)
	}
	select {
	case frame := <-gateway.sent:
		t.Fatalf("a refused answer reached the kernel: %v", frame)
	default:
	}
	// The kernel's own refusal comes back in its words, and the question waits on.
	answers := []questionAnswer{{Selected: []string{"developers"}}, {Selected: []string{"Setup", "Results"}, Text: " keep it\nshort "}}
	done := answerAsync(app, "q-1", answers, false)
	sent := waitFrame(t, gateway)
	payload, _ := sent["payload"].(map[string]any)
	if sent["type"] != "question.answer" || sent["session_id"] != s.ID || sent["id"] == "" || payload["question_id"] != "q-1" {
		t.Fatalf("answer frame = %v", sent)
	}
	given, _ := payload["answers"].([]any)
	first, _ := given[0].(map[string]any)
	second, _ := given[1].(map[string]any)
	if len(given) != 2 || first["selected"].([]any)[0] != "Developers" || second["text"] != "keep it\nshort" {
		t.Fatalf("answers sent = %v", given)
	}
	conn.WriteJSON(map[string]any{"type": "error", "payload": map[string]any{"code": "invalid_answer",
		"message": "question 2 takes only one option", "request_id": sent["id"]}})
	refusal(t, <-done, http.StatusBadRequest, "question 2 takes only one option")
	if session, _ := app.Session(s.ID); len(session.Questions) != 1 {
		t.Fatal("a refused answer ended the question")
	}
	done = answerAsync(app, "q-1", answers, false)
	waitFrame(t, gateway)
	conn.WriteJSON(resolvedFrame(s.ID, "q-1", questionAnswered))
	if err := <-done; err != nil {
		t.Fatalf("answer = %v", err)
	}
	result := waitEvent(t, events, func(e Event) bool { return e.Type == "question_result" })
	if result.QuestionID != "q-1" || result.Status != questionAnswered || result.TurnID != turnID {
		t.Fatalf("question result = %+v", result)
	}
	if session, _ := app.Session(s.ID); len(session.Questions) != 0 {
		t.Fatalf("an answered question still waits: %+v", session.Questions)
	}
	refusal(t, app.AnswerQuestion(context.Background(), "q-1", answers, false), http.StatusConflict, "no longer waiting")
	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + s.ID, MessageID: turnID,
		Payload: map[string]any{"Status": "completed", "FinalContent": "Here is the outline."}})
	waitEvent(t, events, func(e Event) bool { return e.Type == "turn_done" })
	session, _ := app.Session(s.ID)
	want := "> **Midden asked:** Who is the article for?\n>\n> **Your answer:** Developers\n>\n" +
		"> **Midden asked:** Which sections should it have?\n>\n> **Your answer:** Setup, Results; keep it short\n\nHere is the outline."
	if got := session.Messages[len(session.Messages)-1].Content; got != want {
		t.Fatalf("reply = %q, want %q", got, want)
	}
}

// A cancelled question, one that runs out of time, and one the turn outlives
// each end in the conversation; an answer the kernel never confirms fails.
func TestQuestionsEndWhenCancelledExpiredOrTheirTurnEnds(t *testing.T) {
	app, chat, gateway := chatApp(t)
	events := watchEvents(app)
	s, _ := app.NewSession("question endings")
	turnID, err := app.StartTurn(s.ID, "write it")
	if err != nil {
		t.Fatal(err)
	}
	waitFrame(t, gateway)
	conn := <-gateway.conns
	ask := func(id string) {
		t.Helper()
		if err := conn.WriteJSON(askFrame(s.ID, id, []map[string]any{audienceQuestion})); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, events, func(e Event) bool { return e.Type == "question" && e.QuestionID == id })
	}

	ask("q-cancel")
	done := answerAsync(app, "q-cancel", nil, true)
	cancel := waitFrame(t, gateway)
	if payload, _ := cancel["payload"].(map[string]any); cancel["type"] != "question.cancel" || payload["question_id"] != "q-cancel" {
		t.Fatalf("cancel frame = %v", cancel)
	}
	conn.WriteJSON(resolvedFrame(s.ID, "q-cancel", questionCancelled))
	if err := <-done; err != nil {
		t.Fatalf("cancel = %v", err)
	}

	ask("q-expired")
	conn.WriteJSON(resolvedFrame(s.ID, "q-expired", questionExpired))
	if e := waitEvent(t, events, func(e Event) bool { return e.Type == "question_result" && e.QuestionID == "q-expired" }); e.Status != questionExpired {
		t.Fatalf("expired question = %+v", e)
	}

	// An answer that crosses the question's end is told so.
	ask("q-crossed")
	done = answerAsync(app, "q-crossed", []questionAnswer{{Selected: []string{"Managers"}}}, false)
	waitFrame(t, gateway)
	conn.WriteJSON(resolvedFrame(s.ID, "q-crossed", questionExpired))
	refusal(t, <-done, http.StatusConflict, "time ran out")

	// The kernel sends a waiting question again to a socket that joins; it shows once.
	ask("q-unconfirmed")
	conn.WriteJSON(askFrame(s.ID, "q-unconfirmed", []map[string]any{audienceQuestion}))
	ctx, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	refusal(t, app.AnswerQuestion(ctx, "q-unconfirmed", []questionAnswer{{Text: "Both"}}, false), http.StatusGatewayTimeout, "did not confirm")
	waitFrame(t, gateway)

	chat.kernelEvent(kernelEvent{Kind: "agent.turn.end", ChatID: "web:" + s.ID, MessageID: turnID,
		Payload: map[string]any{"Status": "completed", "FinalContent": "Done."}})
	ended := waitEvent(t, events, func(e Event) bool { return e.Type == "question_result" && e.QuestionID == "q-unconfirmed" })
	if ended.Status != questionEnded {
		t.Fatalf("a question its turn outlived = %+v", ended)
	}
	waitEvent(t, events, func(e Event) bool { return e.Type == "turn_done" })
	for len(events) > 0 {
		if e := <-events; e.Type == "question" && e.QuestionID == "q-unconfirmed" {
			t.Fatal("a question the kernel sent again was shown twice")
		}
	}
	session, _ := app.Session(s.ID)
	want := "> **Midden asked:** Who is the article for?\n>\n> You cancelled the question.\n\n" +
		"> **Midden asked:** Who is the article for?\n>\n> The question wasn't answered in time.\n\n" +
		"> **Midden asked:** Who is the article for?\n>\n> The question wasn't answered in time.\n\nDone."
	if got := session.Messages[len(session.Messages)-1].Content; got != want || len(session.Questions) != 0 {
		t.Fatalf("reply = %q, want %q; waiting %+v", got, want, session.Questions)
	}
}

func TestQuestionAnswersAreRefusedUnlessTheyAreAnswersOrACancel(t *testing.T) {
	app := newTestApp(t)
	for _, body := range []any{map[string]any{}, map[string]any{"cancel": true, "answers": []any{}}, map[string]any{"cancel": false}} {
		if reply := callCore(t, app, http.MethodPost, "/api/questions/q-1", body); reply.status != http.StatusBadRequest {
			t.Fatalf("%v: status %d %s", body, reply.status, reply.body)
		}
	}
	if reply := callCore(t, app, http.MethodPost, "/api/questions/q-1", map[string]any{"cancel": true}); reply.status != http.StatusConflict ||
		!strings.Contains(string(reply.body), "no longer waiting") {
		t.Fatalf("a question that isn't waiting: %d %s", reply.status, reply.body)
	}
	// Answers are not taken twice at once.
	app.questions["q-2"] = &pendingQuestion{ID: "q-2", SessionID: "s", TurnID: "t", sending: true,
		Questions: []questionItem{{Question: "Which?", Options: []questionOption{{Label: "A"}, {Label: "B"}}}}}
	if reply := callCore(t, app, http.MethodPost, "/api/questions/q-2", map[string]any{"answers": []any{map[string]any{"selected": []string{"A"}}}}); reply.status != http.StatusConflict ||
		!strings.Contains(string(reply.body), "already on its way") {
		t.Fatalf("a second answer at once: %d %s", reply.status, reply.body)
	}
}
