package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingHost is an AskHost that records each call and answers itself
// after `after` (never when zero).
type recordingHost struct {
	mu     sync.Mutex
	after  time.Duration
	calls  []string
	closed []AskAnswer
	auto   AskAnswer
}

func (h *recordingHost) note(c string) {
	h.mu.Lock()
	h.calls = append(h.calls, c)
	h.mu.Unlock()
}

func (h *recordingHost) AskAutoAt(_ string, a Ask) *time.Time {
	h.mu.Lock()
	after := h.after
	h.mu.Unlock()
	if after == 0 {
		return nil
	}
	at := a.Asked.Add(after)
	return &at
}
func (h *recordingHost) AskOpened(string, Ask) error         { h.note("opened"); return nil }
func (h *recordingHost) AskWaiting(string, Ask)              { h.note("waiting") }
func (h *recordingHost) AskRetimed(string, Ask)              { h.note("retimed") }
func (h *recordingHost) AskAutoAnswer(string, Ask) AskAnswer { return h.auto }
func (h *recordingHost) AskClosed(_ string, _ Ask, ans AskAnswer, expired bool) AskAnswer {
	if expired {
		h.note("expired")
	} else {
		h.note("closed")
	}
	h.mu.Lock()
	h.closed = append(h.closed, ans)
	h.mu.Unlock()
	ans.Text += " (settled)"
	return ans
}

func (h *recordingHost) seen() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.calls...)
}

func newAskEngine(h AskHost) *Engine { return New(Config{Store: newMemStore(), AskHost: h}) }

// ask runs Ask in the background and waits until it is answerable.
func ask(t *testing.T, e *Engine, ctx context.Context, a Ask) <-chan AskAnswer {
	t.Helper()
	out := make(chan AskAnswer, 1)
	go func() {
		ans, err := e.Ask(ctx, "s1", a)
		if err != nil {
			ans.Text = "error: " + err.Error()
		}
		out <- ans
	}()
	require.Eventually(t, func() bool { _, ok := e.PendingAsk("s1", a.ID); return ok }, time.Second, time.Millisecond)
	return out
}

func TestAsk_APersonAnswers(t *testing.T) {
	h := &recordingHost{}
	e := newAskEngine(h)
	got := ask(t, e, context.Background(), Ask{ID: "r1", Kind: AskApproval, Tool: "Bash", Text: "run ls"})

	pend := e.PendingAsks("s1")
	require.Len(t, pend, 1)
	assert.Equal(t, "run ls", pend[0].Text)
	assert.True(t, e.AsksOpen("s1"))

	require.NoError(t, e.Answer("s1", "r1", AskAnswer{Allow: true, Text: "ok"}))
	ans := <-got
	assert.True(t, ans.Allow)
	assert.Equal(t, "ok (settled)", ans.Text, "the asker gets the host's settled answer")
	assert.Equal(t, []string{"opened", "waiting", "closed"}, h.seen())
	assert.ErrorIs(t, e.Answer("s1", "r1", AskAnswer{}), ErrUnknownRequest, "an ask is answered once")
	assert.Empty(t, e.PendingAsks("s1"))
}

func TestAsk_AnswersItselfAtItsDeadline(t *testing.T) {
	h := &recordingHost{after: 20 * time.Millisecond, auto: AskAnswer{Allow: true, Text: "suggested"}}
	e := newAskEngine(h)
	got := ask(t, e, context.Background(), Ask{ID: "q1", Kind: AskQuestion})
	ans := <-got
	assert.True(t, ans.Auto, "the deadline answered it")
	assert.Equal(t, "suggested (settled)", ans.Text)
}

func TestAsk_RetimeReadsTheDeadlineAgain(t *testing.T) {
	h := &recordingHost{auto: AskAnswer{Allow: true}}
	e := newAskEngine(h)
	got := ask(t, e, context.Background(), Ask{ID: "q1", Kind: AskQuestion})

	h.mu.Lock()
	h.after = time.Millisecond // the setting changed to "answer now"
	h.mu.Unlock()
	e.RetimeAsks("s1")
	ans := <-got
	assert.True(t, ans.Auto)
	assert.Contains(t, h.seen(), "retimed")
}

func TestAsk_ExpiresWithItsTurn(t *testing.T) {
	h := &recordingHost{}
	e := newAskEngine(h)
	ctx, cancel := context.WithCancel(context.Background())
	got := ask(t, e, ctx, Ask{ID: "r1", Kind: AskApproval})
	cancel()
	ans := <-got
	assert.Contains(t, ans.Text, "context canceled")
	assert.Equal(t, []string{"opened", "waiting", "expired"}, h.seen())
	assert.False(t, e.AsksOpen("s1"))
}

func TestAsk_PauseExpiresAndRefusesUntilResumed(t *testing.T) {
	h := &recordingHost{}
	e := newAskEngine(h)
	got := ask(t, e, context.Background(), Ask{ID: "r1", Kind: AskApproval})

	done := e.PauseAsks("s1")
	require.Len(t, done, 1)
	<-done[0]
	assert.Contains(t, (<-got).Text, "context canceled")
	assert.Empty(t, e.PendingAsks("s1"))

	_, err := e.Ask(context.Background(), "s1", Ask{ID: "r2"})
	assert.ErrorIs(t, err, ErrAsksPaused)
	e.ResumeAsks("s1")
	got = ask(t, e, context.Background(), Ask{ID: "r3"})
	require.NoError(t, e.Answer("s1", "r3", AskAnswer{Allow: true}))
	assert.True(t, (<-got).Allow)
}

// Respond answers only the engine's own prompts, never a host's ask.
func TestRespond_AnswersOnlyTheEnginesOwnAsks(t *testing.T) {
	h := &recordingHost{}
	e := newAskEngine(h)
	e.runs["s1"] = &run{cancel: func() {}, done: make(chan struct{})}
	got := ask(t, e, context.Background(), Ask{ID: "r1", Kind: AskApproval})
	assert.ErrorIs(t, e.Respond("s1", "r1", true, ""), ErrUnknownRequest)
	assert.False(t, e.AwaitingInput("s1"), "a host's ask is not the engine's own prompt")
	require.NoError(t, e.Answer("s1", "r1", AskAnswer{Allow: true}))
	<-got
}
