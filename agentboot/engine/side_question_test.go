package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
)

// sideAgent opens scripted sessions whose process can answer a side
// question; it exercises Engine.SideQuestion without the CLI.
type sideAgent struct {
	answer    agentboot.SideQuestionAnswer
	holdTurn  bool
	blockSide bool
	// noSide makes the agent declare no side question (Support).
	noSide bool

	mu       sync.Mutex
	sessions []*sideSession
	openOpts []agentboot.ExecutionOptions
}

func (a *sideAgent) Type() agentboot.AgentType { return agentboot.AgentTypeClaude }
func (a *sideAgent) IsAvailable() bool         { return true }

// Support declares the side question unless noSide.
func (a *sideAgent) Support(context.Context) agentboot.Support {
	if a.noSide {
		return agentboot.Support{}
	}
	return agentboot.Support{Controls: []agentboot.ControlKind{agentboot.ControlSideQuestion}}
}

func (a *sideAgent) Execute(context.Context, string, agentboot.ExecutionOptions) (agentboot.ExecutionHandle, error) {
	return nil, errors.New("sideAgent: one-shot Execute not scripted")
}

func (a *sideAgent) Open(_ context.Context, prompt string, opts agentboot.ExecutionOptions) (agentboot.PersistentSession, error) {
	s := &sideSession{
		answer:    a.answer,
		hold:      a.holdTurn,
		blockSide: a.blockSide,
		release:   make(chan struct{}),
		started:   make(chan struct{}),
		closed:    make(chan struct{}),
		idle:      opts.NoInitialTurn,
	}
	if opts.NoInitialTurn {
		s.state = agentboot.SessionStateIdle
	}
	a.mu.Lock()
	a.sessions = append(a.sessions, s)
	a.openOpts = append(a.openOpts, opts)
	a.mu.Unlock()
	return s, nil
}

func (a *sideAgent) last() *sideSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[len(a.sessions)-1]
}

// waitSession waits until Open has produced the session.
func (a *sideAgent) waitSession(t *testing.T) *sideSession {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		n := len(a.sessions)
		a.mu.Unlock()
		if n > 0 {
			return a.last()
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the agent's session was never opened")
	return nil
}

// sideSession is a minimal PersistentSession: one turn (optionally held open)
// plus a side question that answers from memory.
type sideSession struct {
	answer    agentboot.SideQuestionAnswer
	hold      bool
	blockSide bool
	// idle is a session opened without a turn: Events stays open and quiet
	// until Close.
	idle bool

	release   chan struct{}
	started   chan struct{}
	closed    chan struct{}
	closeOnce sync.Once

	once sync.Once
	mu   sync.Mutex
	// state is Running until the scripted turn completes.
	state      agentboot.SessionState
	outputSeen bool
	questions  []string
}

func (s *sideSession) Events() <-chan agentboot.StreamEvent {
	events := make(chan agentboot.StreamEvent, 8)
	if s.idle {
		go func() {
			defer close(events)
			<-s.closed
		}()
		return events
	}
	go func() {
		defer close(events)
		events <- agentboot.MessageEvent{Raw: "turn output"}
		s.mu.Lock()
		s.outputSeen = true
		s.mu.Unlock()
		s.once.Do(func() { close(s.started) })
		if s.hold {
			<-s.release
		}
		s.mu.Lock()
		s.state = agentboot.SessionStateIdle
		s.mu.Unlock()
		events <- agentboot.TurnCompleteEvent{Result: &agentboot.Result{Output: "ok"}}
	}()
	return events
}

func (s *sideSession) Status() agentboot.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == "" {
		return agentboot.SessionStateRunning
	}
	return s.state
}

func (s *sideSession) TurnOutputSeen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outputSeen
}

func (s *sideSession) SideQuestion(ctx context.Context, question string) (agentboot.SideQuestionAnswer, error) {
	s.mu.Lock()
	s.questions = append(s.questions, question)
	s.mu.Unlock()
	if s.blockSide {
		<-ctx.Done()
		return agentboot.SideQuestionAnswer{}, ctx.Err()
	}
	return s.answer, nil
}

func (s *sideSession) Send(context.Context, string) error                  { return nil }
func (s *sideSession) Inject(context.Context, string) error                { return nil }
func (s *sideSession) SetModel(context.Context, string) error              { return nil }
func (s *sideSession) SetPermissionMode(context.Context, string) error     { return nil }
func (s *sideSession) ApplySettings(context.Context, map[string]any) error { return nil }
func (s *sideSession) Respond(string, agentboot.ControlResponse) error     { return nil }
func (s *sideSession) Interrupt(context.Context) error                     { return nil }
func (s *sideSession) StopTask(context.Context, string) error              { return nil }
func (s *sideSession) Close(context.Context) error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func newSideEngine(t *testing.T, agent *sideAgent) (*Engine, *memStore, chan TurnEnd) {
	t.Helper()
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	require.NoError(t, err)
	svc.RegisterAgent(agentboot.AgentTypeClaude, agent)
	store := newMemStore()
	endCh := make(chan TurnEnd, 1)
	e := New(Config{
		Agent: svc,
		Store: store,
		Pool:  pool.New(pool.Config{MaxSessions: 4, IdleTimeout: time.Minute}),
		OnTurnEnd: func(id string, end TurnEnd) {
			endCh <- end
		},
	})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	return e, store, endCh
}

// A side question answers off the record: the transcript does not grow and no
// turn is started.
func TestEngine_SideQuestion_OffTheRecord(t *testing.T) {
	agent := &sideAgent{answer: agentboot.SideQuestionAnswer{Response: "banana"}}
	e, store, endCh := newSideEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "remember banana", false, nil))
	require.NoError(t, (<-endCh).Err)
	before := store.count("s1")

	got, err := e.SideQuestion(context.Background(), "s1", t.TempDir(), "what word?", false, nil)
	require.NoError(t, err)
	assert.Equal(t, "banana", got.Response)
	assert.Equal(t, before, store.count("s1"), "a side question must not write to the transcript")
	assert.False(t, e.Busy("s1"), "a side question must not claim a turn")
}

// Asking while a turn runs works and does not disturb the turn.
func TestEngine_SideQuestion_WhileTurnRuns(t *testing.T) {
	agent := &sideAgent{answer: agentboot.SideQuestionAnswer{Response: "42"}, holdTurn: true}
	e, store, endCh := newSideEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "long task", false, nil))
	sess := agent.waitSession(t)
	select {
	case <-sess.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the turn never started")
	}
	require.True(t, e.Busy("s1"))
	// The resident is registered just after its reader starts; wait for it.
	for i := 0; i < 200; i++ {
		if _, ok := e.residentFor("s1"); ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	before := store.count("s1")

	got, err := e.SideQuestion(context.Background(), "s1", t.TempDir(), "quick question", false, nil)
	require.NoError(t, err, "a running turn must not block a side question")
	assert.Equal(t, "42", got.Response)
	assert.True(t, e.Busy("s1"), "the turn is still running")
	assert.Equal(t, before, store.count("s1"), "the side question wrote nothing")

	close(sess.release)
	require.NoError(t, (<-endCh).Err, "the interrupted turn still completes normally")
}

// Canceling the caller withdraws the side question.
func TestEngine_SideQuestion_Cancel(t *testing.T) {
	agent := &sideAgent{blockSide: true}
	e, _, endCh := newSideEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	require.NoError(t, (<-endCh).Err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := e.SideQuestion(ctx, "s1", t.TempDir(), "slow question", false, nil)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("canceling the context did not return")
	}
}

// Without a live process there is no context to share: the host is told to
// start the conversation first.
func TestEngine_SideQuestion_NoProcess(t *testing.T) {
	agent := &sideAgent{answer: agentboot.SideQuestionAnswer{Response: "x"}}
	e, _, _ := newSideEngine(t, agent)
	_, err := e.SideQuestion(context.Background(), "never-started", t.TempDir(), "hi", false, nil)
	assert.ErrorIs(t, err, agentboot.ErrNoProcess)
}

// A session whose process is gone (idle-evicted or a host restart) is opened
// again for the question and left resident for the next message.
func TestEngine_SideQuestion_ResurrectsStoppedSession(t *testing.T) {
	agent := &sideAgent{answer: agentboot.SideQuestionAnswer{Response: "from the transcript"}}
	e, store, _ := newSideEngine(t, agent)

	got, err := e.SideQuestion(context.Background(), "s1", t.TempDir(), "what did we discuss?", true, nil)
	require.NoError(t, err)
	assert.Equal(t, "from the transcript", got.Response)
	assert.False(t, e.Busy("s1"), "a side question must not claim a turn")
	assert.Equal(t, 0, store.count("s1"), "resurrecting writes nothing to the transcript")
	if _, ok := e.residentFor("s1"); !ok {
		t.Fatal("the opened process must stay resident for the next message")
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()
	require.Len(t, agent.openOpts, 1)
	assert.True(t, agent.openOpts[0].Resume, "the stopped session is resumed")
	assert.True(t, agent.openOpts[0].NoInitialTurn, "no user turn is submitted")
}

// An agent that declares no side question is told so at once: no process is
// opened just to find out.
func TestEngine_SideQuestion_UnsupportedOpensNothing(t *testing.T) {
	agent := &sideAgent{noSide: true}
	e, _, _ := newSideEngine(t, agent)
	_, err := e.SideQuestion(context.Background(), "s1", t.TempDir(), "hi", true, nil)
	assert.ErrorIs(t, err, agentboot.ErrSideQuestionUnsupported)
	agent.mu.Lock()
	defer agent.mu.Unlock()
	assert.Empty(t, agent.openOpts, "no process may be opened for an agent without side questions")
}
