package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// kernelChat runs the App's turns on the kernel. Each turn opens the
// conversation's web chat socket, sends the message with the turn's id, and
// streams the reply from the socket. The turn's end, its tool calls and the
// approvals it asks for come through the hook, scoped by that id. A turn the
// kernel runs on its own in one of the App's conversations, such as a
// scheduled task's, comes through the hook too, and its reply is kept.
type kernelChat struct {
	app    *App
	kernel *kernelProcess

	mu    sync.Mutex
	turns map[string]*chatTurn // by turn id
}

type chatTurn struct {
	sessionID, turnID string
	ctx               context.Context // ends with the turn
	ended             chan turnOutcome
	stopping          atomic.Bool
	// send writes a frame on the turn's socket.
	send func(frame map[string]any) error

	mu      sync.Mutex
	calls   map[string][]string // tool -> ids of its calls that have not ended
	pending map[string]string   // call id -> what the call shows in the conversation once it succeeds
	notes   []string            // what the turn's message and send_file calls and its questions showed, in order
	asked   map[string][]questionItem
	answers map[string]*answerWait // by the id of the frame that carries the answer
}

// answerWait is an answer on its way to the kernel: done gets nil once the
// kernel took it, or why it didn't.
type answerWait struct {
	question string
	cancel   bool
	answers  []questionAnswer
	done     chan error
}

// finish tells the answer how its question ended; it waits for one word.
func (w *answerWait) finish(err error) {
	select {
	case w.done <- err:
	default:
	}
}

// toolNote is what a tool call shows the person in the conversation: a message
// the assistant sent into it, or a file it sent. A message sent to another
// chat shows nothing here.
func toolNote(tool string, arguments any) string {
	args, _ := arguments.(map[string]any)
	text := func(key string) string { value, _ := args[key].(string); return strings.TrimSpace(value) }
	switch tool {
	case "message":
		if text("channel") == "" && text("chat_id") == "" {
			return text("content")
		}
	case "send_file":
		if path := text("path"); path != "" {
			return "Sent file: " + path
		}
	}
	return ""
}

// withNotes puts what the turn's tool calls showed before its final reply.
func (t *chatTurn) withNotes(final string, err error) (string, error) {
	if err != nil {
		return final, err
	}
	t.mu.Lock()
	parts := append([]string{}, t.notes...)
	t.mu.Unlock()
	if strings.TrimSpace(final) != "" {
		parts = append(parts, final)
	}
	return strings.Join(parts, "\n\n"), nil
}

// turnOutcome is how the kernel says a turn ended.
type turnOutcome struct {
	Status, Final, Error string
}

func newKernelChat(app *App, kernel *kernelProcess) *kernelChat {
	return &kernelChat{app: app, kernel: kernel, turns: map[string]*chatTurn{}}
}

func (t *chatTurn) end(outcome turnOutcome) {
	select {
	case t.ended <- outcome:
	default:
	}
}

func (o turnOutcome) result() (string, error) {
	switch o.Status {
	case "completed":
		return o.Final, nil
	case "aborted":
		return "", context.Canceled
	}
	if o.Error == "" {
		o.Error = "the assistant's turn failed"
	}
	return "", errors.New(o.Error)
}

// Process runs one turn and returns the assistant's final reply.
func (c *kernelChat) Process(ctx context.Context, sessionID, turnID, text string) (string, error) {
	waitCtx, cancel := context.WithTimeout(ctx, kernelStartTimeout)
	err := c.kernel.waitReady(waitCtx)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("the assistant is not running: %w", err)
	}
	port, token, exited := c.kernel.endpoint()
	turnCtx, endTurn := context.WithCancel(context.Background())
	defer endTurn()
	turn := &chatTurn{sessionID: sessionID, turnID: turnID, ctx: turnCtx, ended: make(chan turnOutcome, 1), calls: map[string][]string{},
		pending: map[string]string{}, asked: map[string][]questionItem{}, answers: map[string]*answerWait{}}
	c.mu.Lock()
	c.turns[turnID] = turn
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.turns, turnID); c.mu.Unlock() }()
	// A question still showing when the turn ends waits no more.
	defer c.app.turnQuestionsEnded(turnID)

	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	address := fmt.Sprintf("ws://127.0.0.1:%d/web/ws?session_id=%s", port, url.QueryEscape(sessionID))
	conn, _, err := dialer.DialContext(ctx, address, http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("could not reach the assistant: %w", err)
	}
	defer conn.Close()
	var writeMu sync.Mutex
	turn.send = func(frame map[string]any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(frame)
	}
	send := func(id, content string) error {
		return turn.send(map[string]any{"type": "message.send", "id": id, "session_id": sessionID,
			"payload": map[string]any{"content": content}})
	}
	lost := make(chan error, 1)
	go c.readFrames(conn, turn, lost)
	if err := send(turnID, text); err != nil {
		return "", fmt.Errorf("could not send the message to the assistant: %w", err)
	}
	select {
	case outcome := <-turn.ended:
		return turn.withNotes(outcome.result())
	case <-exited:
		return "", errors.New("the assistant stopped unexpectedly; it restarts by itself, so try again in a moment")
	case err := <-lost:
		// The hook may still report the end the socket did not show.
		select {
		case outcome := <-turn.ended:
			return turn.withNotes(outcome.result())
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(5 * time.Second):
			return "", fmt.Errorf("lost the connection to the assistant: %v", err)
		}
	case <-ctx.Done():
		turn.stopping.Store(true)
		if send("stop-"+turnID, "/stop") == nil {
			select {
			case <-turn.ended:
			case <-exited:
			case <-time.After(15 * time.Second):
			}
		}
		return "", ctx.Err()
	}
}

// readFrames streams the reply: each message frame carries the reply so far.
// Tool-call and thinking frames are left to the hook's events. Questions the
// assistant asks come here too, and so does the kernel's word on each.
func (c *kernelChat) readFrames(conn *websocket.Conn, turn *chatTurn, lost chan<- error) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			select {
			case lost <- err:
			default:
			}
			return
		}
		var frame struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		if frame.Type == "question.resolved" {
			// Even a turn being stopped drops the questions it no longer waits on.
			c.questionResolved(turn, frame.Payload)
			continue
		}
		if turn.stopping.Load() {
			continue
		}
		switch frame.Type {
		case "message.create", "message.update":
			var message struct {
				Kind    string  `json:"kind"`
				Content *string `json:"content"`
			}
			if json.Unmarshal(frame.Payload, &message) == nil && message.Kind == "" && message.Content != nil {
				c.app.emit(Event{Type: "delta", SessionID: turn.sessionID, TurnID: turn.turnID, Text: *message.Content})
			}
		case "question.create":
			c.questionAsked(turn, frame.Payload)
		case "error":
			var failure struct {
				Code      string `json:"code"`
				Message   string `json:"message"`
				RequestID string `json:"request_id"`
			}
			if json.Unmarshal(frame.Payload, &failure) != nil {
				continue
			}
			if failure.RequestID == turn.turnID {
				turn.end(turnOutcome{Status: "error", Error: "the assistant refused the message: " + failure.Message})
				continue
			}
			c.answerRefused(turn, failure.RequestID, failure.Code, failure.Message)
		}
	}
}

// questionAsked shows the person the questions of a question.create frame,
// with what sends their answers back on this turn's socket.
func (c *kernelChat) questionAsked(turn *chatTurn, payload json.RawMessage) {
	var prompt struct {
		QuestionID string         `json:"question_id"`
		Questions  []questionItem `json:"questions"`
		ExpiresAt  int64          `json:"expires_at"`
	}
	if json.Unmarshal(payload, &prompt) != nil || strings.TrimSpace(prompt.QuestionID) == "" || len(prompt.Questions) == 0 {
		return
	}
	turn.mu.Lock()
	turn.asked[prompt.QuestionID] = prompt.Questions
	turn.mu.Unlock()
	question := &pendingQuestion{ID: prompt.QuestionID, SessionID: turn.sessionID, TurnID: turn.turnID, Questions: prompt.Questions,
		respond: c.answerer(turn, prompt.QuestionID)}
	if prompt.ExpiresAt > 0 {
		question.ExpiresAt = time.UnixMilli(prompt.ExpiresAt)
	}
	c.app.showQuestion(question)
}

// answerer sends the person's answers to question id of turn, or cancels it,
// and waits until the kernel takes them: question.resolved confirms them, and
// an error frame about them refuses them.
func (c *kernelChat) answerer(turn *chatTurn, id string) func(context.Context, []questionAnswer, bool) error {
	return func(ctx context.Context, answers []questionAnswer, cancel bool) error {
		frameID := randomID()
		wait := &answerWait{question: id, cancel: cancel, answers: answers, done: make(chan error, 1)}
		turn.mu.Lock()
		turn.answers[frameID] = wait
		turn.mu.Unlock()
		defer func() { turn.mu.Lock(); delete(turn.answers, frameID); turn.mu.Unlock() }()
		frame := map[string]any{"type": "question.answer", "id": frameID, "session_id": turn.sessionID,
			"payload": map[string]any{"question_id": id, "answers": answers}}
		if cancel {
			frame = map[string]any{"type": "question.cancel", "id": frameID, "session_id": turn.sessionID,
				"payload": map[string]any{"question_id": id}}
		}
		if err := turn.send(frame); err != nil {
			return fmt.Errorf("could not send the answer to the assistant: %w", err)
		}
		select {
		case err := <-wait.done:
			return err
		case <-turn.ctx.Done():
			return refuseAnswer(http.StatusConflict, "the turn ended before the assistant took the answer")
		case <-ctx.Done():
			return refuseAnswer(http.StatusGatewayTimeout, "%v", errQuestionLost)
		}
	}
}

// questionResolved ends a question the kernel no longer waits on: an answer
// on its way hears how it ended, the turn's reply notes what was asked and
// answered, and the page drops the card.
func (c *kernelChat) questionResolved(turn *chatTurn, payload json.RawMessage) {
	var resolved struct {
		QuestionID string `json:"question_id"`
		Outcome    string `json:"outcome"`
	}
	if json.Unmarshal(payload, &resolved) != nil || resolved.QuestionID == "" {
		return
	}
	turn.mu.Lock()
	var given []questionAnswer
	for _, wait := range turn.answers {
		if wait.question != resolved.QuestionID {
			continue
		}
		switch {
		case resolved.Outcome == questionAnswered && !wait.cancel:
			given = wait.answers
			wait.finish(nil)
		case resolved.Outcome == questionCancelled && wait.cancel:
			wait.finish(nil)
		default:
			wait.finish(refuseAnswer(http.StatusConflict, "the question was %s before the answer arrived", outcomeWords(resolved.Outcome)))
		}
	}
	questions, asked := turn.asked[resolved.QuestionID]
	delete(turn.asked, resolved.QuestionID)
	if note := questionNote(questions, resolved.Outcome, given); asked && note != "" {
		turn.notes = append(turn.notes, note)
	}
	turn.mu.Unlock()
	c.app.questionEnded(resolved.QuestionID, resolved.Outcome)
}

// answerRefused tells an answer on its way that the kernel refused it, in the
// kernel's words; the question keeps waiting.
func (c *kernelChat) answerRefused(turn *chatTurn, frameID, code, message string) {
	turn.mu.Lock()
	wait := turn.answers[frameID]
	turn.mu.Unlock()
	if wait == nil {
		return
	}
	switch code {
	case "question_not_waiting":
		wait.finish(refuseAnswer(http.StatusConflict, "this question is no longer waiting for an answer"))
	default:
		if strings.TrimSpace(message) == "" {
			message = code
		}
		wait.finish(refuseAnswer(http.StatusBadRequest, "the assistant did not take the answer: %s", message))
	}
}

func (c *kernelChat) turn(chatID, messageID string) *chatTurn {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn := c.turns[messageID]
	if turn == nil || chatID != "web:"+turn.sessionID {
		return nil
	}
	return turn
}

// kernelEvent ends turns and shows their tool calls.
func (c *kernelChat) kernelEvent(event kernelEvent) {
	turn := c.turn(event.ChatID, event.MessageID)
	if turn == nil {
		if event.Kind == "agent.turn.end" {
			c.reply(event)
		}
		return
	}
	text := func(key string) string { value, _ := event.Payload[key].(string); return value }
	tool := text("Tool")
	switch event.Kind {
	case "agent.turn.end":
		turn.end(turnOutcome{Status: text("Status"), Final: text("FinalContent"), Error: text("Error")})
	case "agent.tool.exec_start":
		id := randomID()
		turn.mu.Lock()
		turn.calls[tool] = append(turn.calls[tool], id)
		if note := toolNote(tool, event.Payload["Arguments"]); note != "" {
			turn.pending[id] = note
		}
		turn.mu.Unlock()
		c.app.emit(Event{Type: "tool", SessionID: turn.sessionID, TurnID: turn.turnID, Tool: tool,
			Arguments: event.Payload["Arguments"], Status: "pending", CallID: id})
	case "agent.tool.exec_end":
		failed, _ := event.Payload["IsError"].(bool)
		turn.mu.Lock()
		id := ""
		if open := turn.calls[tool]; len(open) > 0 {
			id, turn.calls[tool] = open[0], open[1:]
		}
		if note, ok := turn.pending[id]; ok {
			delete(turn.pending, id)
			if !failed {
				turn.notes = append(turn.notes, note)
			}
		}
		turn.mu.Unlock()
		status, verb := "completed", "Finished"
		if failed {
			status, verb = "failed", "Failed"
		}
		seconds, _ := event.Payload["Duration"].(float64)
		c.app.emit(Event{Type: "tool", SessionID: turn.sessionID, TurnID: turn.turnID, Tool: tool, Status: status, CallID: id,
			Result: fmt.Sprintf("%s after %.1f s.", verb, seconds/float64(time.Second))})
	case "agent.tool.exec_skipped":
		c.app.emit(Event{Type: "tool", SessionID: turn.sessionID, TurnID: turn.turnID, Tool: tool, Status: "failed",
			CallID: randomID(), Result: text("Reason")})
	}
}

// reply keeps a turn the kernel ran on its own in one of the App's
// conversations, such as a scheduled task's or a background helper's report:
// its reply joins the conversation. Turns of other chats, and turns that
// didn't complete with a reply, are left alone.
func (c *kernelChat) reply(event kernelEvent) {
	id, ok := strings.CutPrefix(event.ChatID, "web:")
	status, _ := event.Payload["Status"].(string)
	final, _ := event.Payload["FinalContent"].(string)
	if ok && status == "completed" && strings.TrimSpace(final) != "" {
		c.app.addReply(id, final)
	}
}

// kernelApproval asks the person about a tool call of one of the App's
// turns, and answers no for any other.
func (c *kernelChat) kernelApproval(ctx context.Context, request kernelApprovalRequest) kernelApprovalAnswer {
	turn := c.turn(request.ChatID, request.MessageID)
	if turn == nil {
		return kernelApprovalAnswer{Reason: "Midden answers only for its own conversations"}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(turn.ctx, cancel)
	defer stop()
	allow, reason := c.app.askPermission(ctx, turn.sessionID, turn.turnID, request.Tool, request.Arguments, c.kernel.approvalWait())
	return kernelApprovalAnswer{Approved: allow, Reason: reason}
}

// forgetKernelChat removes the kernel's record of one App conversation.
// Compa keeps each chat as <key>.jsonl and <key>.meta.json in its workspace's
// sessions folder, and the metadata names the chat: channel web, chat
// direct:web:<conversation>. Only files whose metadata names this chat, under
// its own key, are removed; anything unreadable is left alone.
func forgetKernelChat(workspace, conversation string) error {
	folder := filepath.Join(workspace, "sessions")
	metas, err := filepath.Glob(filepath.Join(folder, "*.meta.json"))
	if err != nil {
		return err
	}
	for _, meta := range metas {
		raw, err := readBounded(meta, 1<<20)
		if err != nil {
			continue
		}
		var record struct {
			Key   string `json:"key"`
			Scope struct {
				Channel string            `json:"channel"`
				Values  map[string]string `json:"values"`
			} `json:"scope"`
		}
		key := strings.TrimSuffix(filepath.Base(meta), ".meta.json")
		if json.Unmarshal(raw, &record) != nil || record.Key != key || record.Scope.Channel != "web" ||
			record.Scope.Values["chat"] != "direct:web:"+conversation {
			continue
		}
		// The transcript goes first, so a failure leaves the metadata to find it again.
		for _, name := range []string{key + ".jsonl", key + ".meta.json"} {
			path := filepath.Join(folder, name)
			err := os.Remove(path)
			// A scheduled reply can be visible just before Compa releases
			// its Windows transcript handle. Do not retry other failures.
			for delay := 10 * time.Millisecond; sharingViolation(err) && delay <= 160*time.Millisecond; delay *= 2 {
				time.Sleep(delay)
				err = os.Remove(path)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
