package main

// Questions the assistant asks the person with Compa's ask_user tool. While a
// turn waits for the answer, the kernel's web chat sends the questions to the
// turn's socket as a question.create frame. The App shows them as a card in
// the conversation and sends the person's answers back on that socket as
// question.answer, or question.cancel; question.resolved says how they ended.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// questionAnswerLimit is how many characters of their own words a person
	// can give in one answer, as the kernel limits them.
	questionAnswerLimit = 2000
	// questionConfirmTimeout bounds the wait for the kernel to take an answer.
	questionConfirmTimeout = 15 * time.Second
)

// Question outcomes, as the kernel reports them.
const (
	questionAnswered  = "answered"
	questionCancelled = "cancelled"
	questionExpired   = "expired"
	questionEnded     = "ended"
)

// questionOption, questionItem and questionAnswer are the shapes of the
// kernel's question frames.
type questionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

type questionItem struct {
	Header   string           `json:"header,omitempty"`
	Question string           `json:"question"`
	Options  []questionOption `json:"options"`
	Multiple bool             `json:"multiple,omitempty"`
}

type questionAnswer struct {
	Selected []string `json:"selected,omitempty"`
	Text     string   `json:"text,omitempty"`
}

// pendingQuestion is a set of questions waiting for the person's answers.
type pendingQuestion struct {
	ID, SessionID, TurnID string
	Questions             []questionItem
	ExpiresAt             time.Time
	// respond sends the person's answers, or their cancel, and returns once
	// the kernel took them or refused them.
	respond func(ctx context.Context, answers []questionAnswer, cancel bool) error
	// sending is set while an answer is on its way, so one is sent at a time.
	sending bool
}

// questionView is a waiting question as the page shows it.
type questionView struct {
	QuestionID string         `json:"questionId"`
	TurnID     string         `json:"turnId"`
	Questions  []questionItem `json:"questions"`
	ExpiresAt  string         `json:"expiresAt,omitempty"`
}

func (q *pendingQuestion) expiresAt() string {
	if q.ExpiresAt.IsZero() {
		return ""
	}
	return q.ExpiresAt.UTC().Format(time.RFC3339)
}

// questionRefusal is an answer that doesn't fit its questions, or a question
// that no longer waits, with the HTTP status that says so.
type questionRefusal struct {
	status int
	text   string
}

func (e questionRefusal) Error() string { return e.text }

func refuseAnswer(status int, format string, args ...any) error {
	return questionRefusal{status: status, text: fmt.Sprintf(format, args...)}
}

// showQuestion shows a turn's questions to the person. A question already
// shown, such as one the kernel sends again, is shown once.
func (a *App) showQuestion(q *pendingQuestion) {
	a.mu.Lock()
	if _, shown := a.questions[q.ID]; shown {
		a.mu.Unlock()
		return
	}
	a.questions[q.ID] = q
	a.mu.Unlock()
	a.emit(Event{Type: "question", SessionID: q.SessionID, TurnID: q.TurnID, QuestionID: q.ID, Questions: q.Questions,
		ExpiresAt: q.expiresAt()})
}

// questionEnded forgets a question that stopped waiting and tells the page
// how it ended.
func (a *App) questionEnded(id, outcome string) {
	a.mu.Lock()
	q := a.questions[id]
	delete(a.questions, id)
	a.mu.Unlock()
	if q != nil {
		a.emit(Event{Type: "question_result", SessionID: q.SessionID, TurnID: q.TurnID, QuestionID: id, Status: outcome})
	}
}

// turnQuestionsEnded forgets the questions of a turn that ended.
func (a *App) turnQuestionsEnded(turnID string) {
	a.mu.Lock()
	var ended []string
	for id, q := range a.questions {
		if q.TurnID == turnID {
			ended = append(ended, id)
		}
	}
	a.mu.Unlock()
	for _, id := range ended {
		a.questionEnded(id, questionEnded)
	}
}

// waitingQuestionsLocked lists the questions waiting in a conversation, the
// one that stops waiting first first. Callers hold a.mu.
func (a *App) waitingQuestionsLocked(sessionID string) []questionView {
	var views []questionView
	for _, q := range a.questions {
		if q.SessionID == sessionID {
			views = append(views, questionView{QuestionID: q.ID, TurnID: q.TurnID, Questions: q.Questions, ExpiresAt: q.expiresAt()})
		}
	}
	sort.Slice(views, func(i, j int) bool { return views[i].ExpiresAt < views[j].ExpiresAt })
	return views
}

// AnswerQuestion sends the person's answers to a waiting question, one per
// question, or cancels it, and returns once the assistant took them.
func (a *App) AnswerQuestion(ctx context.Context, id string, answers []questionAnswer, cancel bool) error {
	a.mu.Lock()
	q := a.questions[id]
	switch {
	case q == nil:
		a.mu.Unlock()
		return refuseAnswer(http.StatusConflict, "this question is no longer waiting for an answer")
	case q.sending:
		a.mu.Unlock()
		return refuseAnswer(http.StatusConflict, "an answer to this question is already on its way")
	}
	if !cancel {
		var err error
		if answers, err = fitAnswers(q.Questions, answers); err != nil {
			a.mu.Unlock()
			return refuseAnswer(http.StatusBadRequest, "%v", err)
		}
	}
	q.sending = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); q.sending = false; a.mu.Unlock() }()
	ctx, done := context.WithTimeout(ctx, questionConfirmTimeout)
	defer done()
	return q.respond(ctx, answers, cancel)
}

// fitAnswers checks answers against their questions as the kernel does, so
// the person hears at once what doesn't fit: one answer per question, each
// choosing its options by label, one only unless the question takes several,
// or saying something in their own words, or both.
func fitAnswers(questions []questionItem, answers []questionAnswer) ([]questionAnswer, error) {
	if len(answers) != len(questions) {
		return nil, fmt.Errorf("answer each of the %d questions", len(questions))
	}
	fitted := make([]questionAnswer, len(answers))
	for i, answer := range answers {
		question := questions[i]
		out := questionAnswer{Text: strings.TrimSpace(answer.Text)}
		if n := utf8.RuneCountInString(out.Text); n > questionAnswerLimit {
			return nil, fmt.Errorf("the answer to question %d is too long: %d characters, at most %d", i+1, n, questionAnswerLimit)
		}
		for _, selected := range answer.Selected {
			label, ok := optionLabel(question, selected)
			if !ok {
				return nil, fmt.Errorf("question %d has no option %q", i+1, selected)
			}
			if !containsLabel(out.Selected, label) {
				out.Selected = append(out.Selected, label)
			}
		}
		if !question.Multiple && len(out.Selected) > 1 {
			return nil, fmt.Errorf("question %d takes one option", i+1)
		}
		if len(out.Selected) == 0 && out.Text == "" {
			return nil, fmt.Errorf("question %d has no answer: choose an option or write your own", i+1)
		}
		fitted[i] = out
	}
	return fitted, nil
}

// optionLabel is the label of question's option that label names, ignoring
// case, as the kernel matches them.
func optionLabel(question questionItem, label string) (string, bool) {
	label = strings.TrimSpace(label)
	for _, option := range question.Options {
		if strings.EqualFold(option.Label, label) {
			return option.Label, true
		}
	}
	return "", false
}

func containsLabel(labels []string, label string) bool {
	for _, existing := range labels {
		if existing == label {
			return true
		}
	}
	return false
}

// questionNote is what a question that ended shows in the turn's reply: what
// the assistant asked, and the answers, or that it went unanswered. A
// question whose turn ended first shows nothing; the turn's outcome says why.
func questionNote(questions []questionItem, outcome string, answers []questionAnswer) string {
	ending := ""
	switch outcome {
	case questionAnswered:
	case questionCancelled:
		ending = "You cancelled the question."
	case questionExpired:
		ending = "The question wasn't answered in time."
	default:
		return ""
	}
	var lines []string
	for i, question := range questions {
		if i > 0 {
			lines = append(lines, ">")
		}
		lines = append(lines, "> **Midden asked:** "+oneLine(question.Question))
		if outcome == questionAnswered && i < len(answers) {
			lines = append(lines, ">", "> **Your answer:** "+answerWords(answers[i]))
		}
	}
	if outcome == questionAnswered && len(answers) == 0 {
		lines = append(lines, ">", "> Answered.")
	}
	if ending != "" {
		lines = append(lines, ">", "> "+ending)
	}
	return strings.Join(lines, "\n")
}

// answerWords is an answer as one line: the chosen options, then the
// person's own words.
func answerWords(answer questionAnswer) string {
	parts := []string{}
	if len(answer.Selected) > 0 {
		parts = append(parts, strings.Join(answer.Selected, ", "))
	}
	if text := oneLine(answer.Text); text != "" {
		parts = append(parts, text)
	}
	return strings.Join(parts, "; ")
}

// oneLine joins text's lines with spaces, so it stays on its line of a note.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// outcomeWords says how a question ended, for a sentence.
func outcomeWords(outcome string) string {
	switch outcome {
	case questionAnswered:
		return "answered"
	case questionCancelled:
		return "cancelled"
	case questionExpired:
		return "no longer waiting: its time ran out"
	case questionEnded:
		return "no longer waiting: the turn ended"
	}
	return "no longer waiting"
}

// errQuestionLost reports an answer the kernel never confirmed.
var errQuestionLost = errors.New("the assistant did not confirm the answer in time; try again")
