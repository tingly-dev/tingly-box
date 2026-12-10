package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tingly-dev/tingly-box/agentboot"
)

// Asks (.design/agentboot-primitives.md §2, "提问") are the approvals and
// questions a session waits on: from the agent (a permission prompt, an
// AskUserQuestion) or from one of the host's own tools (a GitHub action that
// needs approval). The engine keeps them, one book per session: it opens an
// ask through the host (a card), waits for an answer, answers it itself when
// its deadline comes (auto-answer), re-reads the deadline when asked to, and
// expires it when the turn ends or the session restarts. The host decides
// policy (what is allowed without asking, when an ask answers itself and
// with what) and shows and stores the cards through an AskHost.

// Ask kinds.
const (
	AskApproval = "approval"
	AskQuestion = "question"
)

// Ask is one pending approval or question.
type Ask struct {
	// ID is the request id; the agent's own when it asked.
	ID     string
	Kind   string // AskApproval or AskQuestion
	Tool   string
	Input  map[string]any
	Text   string // what is asked, as shown to a person
	Reason string // why the agent asks, when it says
	Asked  time.Time
	// AutoAt is when the ask answers itself (AskHost.AskAutoAnswer); nil
	// while it waits for a person.
	AutoAt *time.Time
}

// AskAnswer answers an Ask.
type AskAnswer struct {
	Allow   bool
	Text    string            // a free-text answer
	Answers map[string]string // a question's answers, by question
	Scope   string            // how far an approval reaches (host-defined)
	Via     string            // where it came from (host-defined)
	Auto    bool              // the ask answered itself at its deadline
}

// AskHost shows and records a session's asks. The engine calls it in this
// order for each ask: AskAutoAt, AskOpened, AskWaiting, then any number of
// AskAutoAt + AskRetimed, then AskAutoAnswer (only when the deadline answers
// it) and AskClosed.
type AskHost interface {
	// AskAutoAt is when a answers itself; nil waits for a person.
	AskAutoAt(id string, a Ask) *time.Time
	// AskOpened records a new ask, which is answerable once it returns nil.
	// It runs under the session's ask lock: it must not call back into the
	// engine's asks.
	AskOpened(id string, a Ask) error
	// AskWaiting shows the ask (publish it, mark the session waiting).
	AskWaiting(id string, a Ask)
	// AskRetimed records a changed deadline (Engine.RetimeAsks).
	AskRetimed(id string, a Ask)
	// AskAutoAnswer is the answer an ask gives itself at its deadline.
	AskAutoAnswer(id string, a Ask) AskAnswer
	// AskClosed records how the ask ended, answered or expired, and returns
	// the answer the asker gets (a host may complete it).
	AskClosed(id string, a Ask, ans AskAnswer, expired bool) AskAnswer
}

// ErrAsksPaused: the session's asks are paused (PauseAsks, a restart) and
// take no new ask until ResumeAsks.
var ErrAsksPaused = errors.New("the session is restarting: it takes no new approvals or questions")

type askEntry struct {
	ask      Ask
	ch       chan AskAnswer
	retime   chan struct{}
	cancel   context.CancelFunc
	done     chan struct{}
	answered bool
	// byEngine: opened by the engine's own prompter, answerable by Respond.
	byEngine bool
}

type askBook struct {
	mu      sync.Mutex
	pending map[string]*askEntry
	paused  bool
}

func (e *Engine) book(id string) *askBook {
	e.askMu.Lock()
	defer e.askMu.Unlock()
	if e.asks == nil {
		e.asks = map[string]*askBook{}
	}
	b := e.asks[id]
	if b == nil {
		b = &askBook{pending: map[string]*askEntry{}}
		e.asks[id] = b
	}
	return b
}

func (e *Engine) askHostOrDefault() AskHost {
	if e.askHost != nil {
		return e.askHost
	}
	return storeAsks{e}
}

// Ask opens a on session id and waits for its answer: a person's (Answer),
// or the ask's own at its deadline. It returns ctx's error when ctx ends
// first (the ask is closed as expired), and ErrAsksPaused while the
// session's asks are paused.
func (e *Engine) Ask(ctx context.Context, id string, a Ask) (AskAnswer, error) {
	return e.ask(ctx, id, a, false)
}

func (e *Engine) ask(ctx context.Context, id string, a Ask, byEngine bool) (AskAnswer, error) {
	if err := ctx.Err(); err != nil {
		return AskAnswer{}, err
	}
	host := e.askHostOrDefault()
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.Asked.IsZero() {
		a.Asked = time.Now()
	}
	a.AutoAt = host.AskAutoAt(id, a)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	b := e.book(id)
	b.mu.Lock()
	if b.paused {
		b.mu.Unlock()
		return AskAnswer{}, ErrAsksPaused
	}
	// An answer must find the ask as soon as a page can show it.
	if err := host.AskOpened(id, a); err != nil {
		b.mu.Unlock()
		return AskAnswer{}, err
	}
	en := &askEntry{ask: a, ch: make(chan AskAnswer, 1), retime: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}), byEngine: byEngine}
	b.pending[a.ID] = en
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.pending[a.ID] == en {
			delete(b.pending, a.ID)
		}
		b.mu.Unlock()
		close(en.done)
	}()
	host.AskWaiting(id, a)

	var ans AskAnswer
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	arm := func() <-chan time.Time {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		if a.AutoAt == nil {
			return nil
		}
		timer.Reset(time.Until(*a.AutoAt))
		return timer.C
	}
	fire := arm()
wait:
	for {
		select {
		case ans = <-en.ch:
			break wait
		case <-en.retime:
			a.AutoAt = host.AskAutoAt(id, a)
			b.mu.Lock()
			en.ask.AutoAt = a.AutoAt
			b.mu.Unlock()
			host.AskRetimed(id, a)
			fire = arm()
		case <-fire:
			b.mu.Lock()
			still := !b.paused && !en.answered && b.pending[a.ID] == en
			if still {
				en.answered = true
			}
			b.mu.Unlock()
			if !still {
				// Answered at the same moment (theirs wins), or the turn is
				// ending: wait for whichever lands.
				fire = nil
				continue
			}
			ans = host.AskAutoAnswer(id, a)
			ans.Auto = true
			break wait
		case <-ctx.Done():
			break wait
		}
	}
	a.AutoAt = nil
	if err := ctx.Err(); err != nil {
		host.AskClosed(id, a, AskAnswer{}, true)
		return AskAnswer{}, err
	}
	return host.AskClosed(id, a, ans, false), nil
}

// Answer answers session id's pending ask askID. ErrUnknownRequest when there
// is none (already answered, expired, or the asks are paused).
func (e *Engine) Answer(id, askID string, ans AskAnswer) error {
	return e.answer(id, askID, ans, false)
}

func (e *Engine) answer(id, askID string, ans AskAnswer, engineOnly bool) error {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	en, ok := b.pending[askID]
	if !ok || en.answered || b.paused || (engineOnly && !en.byEngine) {
		return ErrUnknownRequest
	}
	en.answered = true
	en.ch <- ans
	return nil
}

// PendingAsk returns session id's ask askID while it still waits for an answer.
func (e *Engine) PendingAsk(id, askID string) (Ask, bool) {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	en, ok := b.pending[askID]
	if !ok || en.answered || b.paused {
		return Ask{}, false
	}
	return en.ask, true
}

// PendingAsks returns every ask session id still waits on, oldest first.
func (e *Engine) PendingAsks(id string) []Ask {
	b := e.book(id)
	b.mu.Lock()
	out := make([]Ask, 0, len(b.pending))
	if !b.paused {
		for _, en := range b.pending {
			if !en.answered {
				out = append(out, en.ask)
			}
		}
	}
	b.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Asked.Before(out[j].Asked) })
	return out
}

// AsksOpen reports whether session id has an ask that has not closed yet,
// answered or not.
func (e *Engine) AsksOpen(id string) bool {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending) > 0
}

// RetimeAsks makes every pending ask of session id read its deadline again
// (the host's auto-answer setting changed).
func (e *Engine) RetimeAsks(id string) {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, en := range b.pending {
		select {
		case en.retime <- struct{}{}:
		default:
		}
	}
}

// PauseAsks expires every pending ask of session id and refuses new ones
// until ResumeAsks: a restart tears the session down under them. It returns
// a channel per expired ask, closed once that ask has closed.
func (e *Engine) PauseAsks(id string) []<-chan struct{} {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.paused = true
	out := make([]<-chan struct{}, 0, len(b.pending))
	for _, en := range b.pending {
		out = append(out, en.done)
		en.cancel()
	}
	return out
}

// ResumeAsks lets session id take asks again after PauseAsks.
func (e *Engine) ResumeAsks(id string) {
	b := e.book(id)
	b.mu.Lock()
	b.paused = false
	b.mu.Unlock()
}

// awaitingEngineAsk reports whether session id has an ask the engine's own
// prompter opened that nobody has answered.
func (e *Engine) awaitingEngineAsk(id string) bool {
	b := e.book(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, en := range b.pending {
		if en.byEngine && !en.answered {
			return true
		}
	}
	return false
}

// approvalTimeout bounds how long the engine's own prompter waits for an
// answer before denying, so an abandoned page does not wedge a turn forever.
const approvalTimeout = 5 * time.Minute

// storeAsks is the AskHost of an engine whose host gives none: asks are
// transcript entries, and one nobody answers is denied after approvalTimeout.
type storeAsks struct{ e *Engine }

func (h storeAsks) AskAutoAt(_ string, a Ask) *time.Time {
	at := a.Asked.Add(approvalTimeout)
	return &at
}

func (h storeAsks) AskOpened(id string, a Ask) error {
	kind := KindApprovalRequest
	if a.Kind == AskQuestion {
		kind = KindAskRequest
	}
	raw, _ := json.Marshal(a.Input)
	h.e.store.Append(id, Entry{Kind: kind, RequestID: a.ID, Content: a.Text, Payload: raw, Timestamp: time.Now()})
	return nil
}

func (storeAsks) AskWaiting(string, Ask)                                     {}
func (storeAsks) AskRetimed(string, Ask)                                     {}
func (storeAsks) AskAutoAnswer(string, Ask) AskAnswer                        { return AskAnswer{} }
func (storeAsks) AskClosed(_ string, _ Ask, ans AskAnswer, _ bool) AskAnswer { return ans }

// enginePrompter is the engine's own prompter for a session whose host gives
// none: each approval or question is an Ask, answered through Respond.
type enginePrompter struct {
	e  *Engine
	id string
}

func (p enginePrompter) OnApproval(ctx context.Context, req agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	ans, err := p.e.ask(ctx, p.id, Ask{ID: req.ID, Kind: AskApproval, Tool: req.ToolName, Input: req.Input, Text: req.ToolName, Reason: req.Reason}, true)
	approved := err == nil && ans.Allow
	label := "denied"
	if approved {
		label = "approved"
	}
	p.e.store.Append(p.id, Entry{Kind: KindApprovalResponse, RequestID: req.ID, Content: label, Timestamp: time.Now()})
	return agentboot.ApprovalResponse{Approved: approved}, nil
}

func (p enginePrompter) OnAsk(ctx context.Context, req agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	ans, err := p.e.ask(ctx, p.id, Ask{ID: req.ID, Kind: AskQuestion, Tool: req.ToolName, Input: req.Input, Text: req.Message, Reason: req.Reason}, true)
	if err != nil {
		ans = AskAnswer{}
	}
	p.e.store.Append(p.id, Entry{Kind: KindAskResponse, RequestID: req.ID, Content: ans.Text, Timestamp: time.Now()})
	return agentboot.AskResponse{Approved: ans.Allow, Response: ans.Text}, nil
}

// autoApprovePrompter wraps a prompter to auto-approve every permission
// request (bypassPermissions) while still deferring AskUserQuestion to it —
// the same split @cc's own executor makes: bypass is unconditional approval
// of tool use, never of a free-form question.
type autoApprovePrompter struct{ inner agentboot.Prompter }

func (p autoApprovePrompter) OnApproval(context.Context, agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	return agentboot.ApprovalResponse{Approved: true}, nil
}
func (p autoApprovePrompter) OnAsk(ctx context.Context, req agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	return p.inner.OnAsk(ctx, req)
}

// Respond answers a pending approval or question of id's live turn.
func (e *Engine) Respond(id, requestID string, approved bool, answer string) error {
	e.mu.Lock()
	r, ok := e.runs[id]
	e.mu.Unlock()
	if !ok {
		return ErrNoTurn
	}
	if r == nil || e.answer(id, requestID, AskAnswer{Allow: approved, Text: answer}, true) != nil {
		return ErrUnknownRequest
	}
	e.Touch(id)
	return nil
}

// prompterFor is the prompter a turn of id answers with: the host's, or the
// engine's own (asks through Respond), wrapped for bypassPermissions and for
// the activity clock.
func (e *Engine) prompterFor(id string, mode string) agentboot.Prompter {
	var p agentboot.Prompter = enginePrompter{e: e, id: id}
	if e.hostPrompter != nil {
		p = e.hostPrompter(id)
	}
	if autoApproves(mode) {
		p = autoApprovePrompter{inner: p}
	}
	return countingPrompter{e: e, id: id, inner: p}
}

// autoApproves reports whether the host should answer permission requests
// itself. Only bypassPermissions promises unconditional approval; every
// other mode keeps Claude Code's own deny/plan/classifier semantics (the
// same policy as @cc's own noApprovalModes).
func autoApproves(mode string) bool { return mode == "bypassPermissions" }
