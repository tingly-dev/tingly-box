package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
)

// fakePersistentAgent opens scripted sessions: the Nth Open runs scripts[N].
// It exercises the engine's pre-output retry of a first turn whose process
// crashes before producing anything.
type fakePersistentAgent struct {
	mu      sync.Mutex
	scripts []fakePersistentScript
	opens   int
	// openPrompts/openOpts record every Open call, in order.
	openPrompts []string
	openOpts    []agentboot.ExecutionOptions
}

// fakePersistentScript describes one opened session's single turn: complete
// with a message, crash before emitting anything, or emit a message and then
// crash mid-turn.
type fakePersistentScript struct {
	crashBeforeOutput bool
	crashAfterOutput  bool
	// errorResult completes the turn with an error result carrying this text
	// (no output), as the CLI does when --resume names a session that is gone.
	errorResult string
	// hold, if set, keeps the turn running until it is closed.
	hold chan struct{}
}

// NewTranscript records its turns as the Claude agent does, as before the
// transcript moved out of the engine.
func (a *fakePersistentAgent) NewTranscript() agentboot.Transcript { return claude.NewTranscript() }

func (a *fakePersistentAgent) Type() agentboot.AgentType { return agentboot.AgentTypeClaude }
func (a *fakePersistentAgent) IsAvailable() bool         { return true }

func (a *fakePersistentAgent) Execute(context.Context, string, agentboot.ExecutionOptions) (agentboot.ExecutionHandle, error) {
	return nil, errors.New("fakePersistentAgent: one-shot Execute not scripted")
}

func (a *fakePersistentAgent) Open(_ context.Context, prompt string, opts agentboot.ExecutionOptions) (agentboot.PersistentSession, error) {
	a.mu.Lock()
	i := a.opens
	a.opens++
	a.openPrompts = append(a.openPrompts, prompt)
	a.openOpts = append(a.openOpts, opts)
	script := fakePersistentScript{}
	if i < len(a.scripts) {
		script = a.scripts[i]
	}
	a.mu.Unlock()
	return newFakePersistentSession(script), nil
}

// fakePersistentSession is a minimal scripted PersistentSession: one turn
// that either completes with a message or terminates the session.
type fakePersistentSession struct {
	script fakePersistentScript

	mu            sync.Mutex
	state         agentboot.SessionState
	once          sync.Once
	outputEmitted bool
}

func newFakePersistentSession(script fakePersistentScript) *fakePersistentSession {
	return &fakePersistentSession{
		script: script,
		state:  agentboot.SessionStateRunning,
	}
}

func (s *fakePersistentSession) setState(st agentboot.SessionState) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

// Events drives the scripted turn for the session's lifetime and closes the
// channel when the session terminates; a completing session's channel stays
// open, like the real one's.
func (s *fakePersistentSession) Events() <-chan agentboot.StreamEvent {
	events := make(chan agentboot.StreamEvent, 16)
	go func() {
		s.once.Do(func() {
			defer close(events)
			if s.script.hold != nil {
				<-s.script.hold
			}
			if s.script.crashBeforeOutput {
				s.terminate(events)
				return
			}
			if s.script.errorResult != "" {
				events <- agentboot.TurnCompleteEvent{Result: &agentboot.Result{Error: s.script.errorResult}}
				s.setState(agentboot.SessionStateIdle)
				return
			}
			events <- agentboot.MessageEvent{Raw: "turn output"}
			s.mu.Lock()
			s.outputEmitted = true
			s.mu.Unlock()
			if s.script.crashAfterOutput {
				s.terminate(events)
				return
			}
			events <- agentboot.TurnCompleteEvent{Result: &agentboot.Result{Output: "ok"}}
			s.setState(agentboot.SessionStateIdle)
		})
	}()
	return events
}

func (s *fakePersistentSession) terminate(events chan<- agentboot.StreamEvent) {
	s.setState(agentboot.SessionStateTerminated)
	events <- agentboot.SessionStateEvent{State: agentboot.SessionStateTerminated, Reason: "process exited: exit status 1"}
}

func (s *fakePersistentSession) Status() agentboot.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// TurnOutputSeen mirrors persistentSession.TurnOutputSeen so the Conductor's
// reporter assertion finds the fake too.
func (s *fakePersistentSession) TurnOutputSeen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outputEmitted
}

func (s *fakePersistentSession) Send(context.Context, string) error                  { return nil }
func (s *fakePersistentSession) Inject(context.Context, string) error                { return nil }
func (s *fakePersistentSession) SetModel(context.Context, string) error              { return nil }
func (s *fakePersistentSession) SetPermissionMode(context.Context, string) error     { return nil }
func (s *fakePersistentSession) ApplySettings(context.Context, map[string]any) error { return nil }
func (s *fakePersistentSession) Respond(string, agentboot.ControlResponse) error     { return nil }
func (s *fakePersistentSession) Interrupt(context.Context) error                     { return nil }
func (s *fakePersistentSession) StopTask(context.Context, string) error              { return nil }
func (s *fakePersistentSession) Close(context.Context) error                         { return nil }

func newPersistentRetryEngine(t *testing.T, agent *fakePersistentAgent) (*Engine, chan TurnEnd) {
	t.Helper()
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	require.NoError(t, err)
	svc.RegisterAgent(agentboot.AgentTypeClaude, agent)
	endCh := make(chan TurnEnd, 1)
	e := New(Config{
		Agent: svc,
		Store: newMemStore(),
		Pool:  pool.New(pool.Config{MaxSessions: 4, IdleTimeout: time.Minute}),
		OnTurnEnd: func(id string, end TurnEnd) {
			endCh <- end
		},
	})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	return e, endCh
}

// A profile edit rewrites the settings file between turns. The resident
// process must relaunch so the new env (output tokens, timeouts, ...) is used;
// otherwise a thread keeps running on the value it started with.
func TestRunPersistentTurn_RelaunchesWhenTheSettingsFileChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"32000"}}`), 0o600))
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{{}, {}}}
	e, endCh := newPersistentRetryEngine(t, agent)
	opts := agentboot.ExecutionOptions{SettingsPath: path}
	launch := func(context.Context) agentboot.ExecutionOptions { return opts }

	require.True(t, e.Start("s1", dir, "one", false, launch))
	require.NoError(t, (<-endCh).Err)
	require.Equal(t, 1, agent.opens)

	// The user edits the profile mid-thread (between turns).
	require.NoError(t, os.WriteFile(path, []byte(`{"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000"}}`), 0o600))

	require.True(t, e.Start("s1", dir, "two", true, launch))
	require.NoError(t, (<-endCh).Err)
	assert.Equal(t, 2, agent.opens, "the resident process must relaunch after the settings changed")
	assert.True(t, agent.openOpts[1].Resume, "the relaunch resumes the same Claude session")
}

func TestRunPersistentTurn_RetriesPreOutputCrash(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashBeforeOutput: true},
		{}, // relaunch completes the turn
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.NoError(t, end.Err, "a pre-output crash on the first turn must be retried into a success")
	assert.Equal(t, 2, agent.opens, "the engine must relaunch exactly once")
}

func TestRunPersistentTurn_RecoversInterruptedTurn(t *testing.T) {
	// Open #1 crashes mid-turn (output seen — the interrupted turn reached
	// the transcript); the recovery relaunch resumes the same Claude session
	// and the CLI replays the turn from its transcript.
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashAfterOutput: true},
		{}, // the recovery relaunch completes the turn
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.NoError(t, end.Err, "a mid-turn crash must be recovered by resuming")
	assert.Equal(t, 2, agent.opens, "exactly one recovery relaunch")

	agent.mu.Lock()
	defer agent.mu.Unlock()
	assert.Equal(t, "", agent.openPrompts[1],
		"the recovery launch must not inject a message — the CLI replays the interrupted turn")
	assert.True(t, agent.openOpts[1].Resume, "the recovery launch must resume the session")
	assert.True(t, agent.openOpts[1].ResumeInterruptedTurn, "the recovery launch must ask the agent to resume the interrupted turn")
	assert.False(t, agent.openOpts[0].ResumeInterruptedTurn, "an ordinary launch must not")
}

func TestRunPersistentTurn_RecoveryFailureSurfaces(t *testing.T) {
	// Both the original process and the recovery relaunch crash mid-turn:
	// one recovery attempt only, then the error surfaces.
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashAfterOutput: true},
		{crashAfterOutput: true},
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.Error(t, end.Err, "a recovery that also fails must surface")
	assert.Equal(t, 2, agent.opens, "exactly one recovery attempt — no loop")
}

// The host-facing Retry mirrors the automatic mid-turn recovery: a manual
// retry of a turn that crashed with staged output resumes the interrupted
// turn (empty prompt, resume, env) and never re-sends the message.
func TestEngineRetry_ResumesInterruptedTurn(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashAfterOutput: true},
		{crashAfterOutput: true}, // the automatic recovery also fails: the turn errors out
		{},                       // the manual retry completes the turn
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.Error(t, end.Err, "the auto-recovery is off in this script: the turn fails")

	require.True(t, e.Retry("s1", t.TempDir(), nil), "a failed turn is retryable")
	end = <-endCh
	require.NoError(t, end.Err)

	agent.mu.Lock()
	defer agent.mu.Unlock()
	assert.Equal(t, "", agent.openPrompts[len(agent.openPrompts)-1],
		"the retry must not inject a message — the CLI replays the interrupted turn")
	assert.True(t, agent.openOpts[len(agent.openOpts)-1].Resume)
}

// A manual Retry with a host Launch keeps the host's options and asks the
// agent to resume the interrupted turn.
func TestEngineRetry_WithLaunchResumesInterruptedTurn(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashAfterOutput: true},
		{crashAfterOutput: true},
		{},
	}}
	e, endCh := newPersistentRetryEngine(t, agent)
	launch := func(context.Context) agentboot.ExecutionOptions {
		return agentboot.ExecutionOptions{Model: "m1"}
	}

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, launch))
	require.Error(t, (<-endCh).Err)
	require.True(t, e.Retry("s1", t.TempDir(), launch))
	require.NoError(t, (<-endCh).Err)

	agent.mu.Lock()
	defer agent.mu.Unlock()
	last := agent.openOpts[len(agent.openOpts)-1]
	assert.True(t, last.ResumeInterruptedTurn, "the retry must ask the agent to resume the interrupted turn")
	assert.Equal(t, "m1", last.Model, "the host's launch options are kept")
}

// A retry of a turn that failed before any output re-sends the recorded
// prompt as a fresh turn: the prompt never reached Claude.
func TestEngineRetry_ResendsPromptAfterPreOutputFailure(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashBeforeOutput: true}, {crashBeforeOutput: true}, {crashBeforeOutput: true},
		{}, // the manual retry completes the turn
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.Error(t, end.Err, "pre-output retries are exhausted")

	require.True(t, e.Retry("s1", t.TempDir(), nil))
	end = <-endCh
	require.NoError(t, end.Err)

	agent.mu.Lock()
	defer agent.mu.Unlock()
	last := len(agent.openPrompts) - 1
	assert.Equal(t, "hello", agent.openPrompts[last], "the prompt is sent again — it never reached Claude")
	assert.False(t, agent.openOpts[last].Resume, "no Claude session exists to resume")
}

// Retry is refused while a turn is in flight.
func TestEngineRetry_Guards(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{}, {crashBeforeOutput: true}, {crashBeforeOutput: true}, {crashBeforeOutput: true},
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	assert.False(t, e.Retry("s1", t.TempDir(), nil), "no turn has run yet")

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	assert.False(t, e.Retry("s1", t.TempDir(), nil), "the session is busy")
	end := <-endCh
	require.NoError(t, end.Err)

	assert.False(t, e.Retry("s1", t.TempDir(), nil), "a clean turn leaves nothing to retry")
}

// A failed turn arms Retry again after a clean one: only the latest turn's
// outcome counts.
func TestEngineRetry_OnlyLatestTurnCounts(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashBeforeOutput: true}, {crashBeforeOutput: true}, {crashBeforeOutput: true},
		{}, // a later clean turn clears the retryable failure
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	end := <-endCh
	require.Error(t, end.Err)
	require.True(t, e.Retry("s1", t.TempDir(), nil), "the failed turn is retryable")
	assert.False(t, e.Retry("s1", t.TempDir(), nil), "retry claims are atomic — no second one")
	<-endCh

	require.True(t, e.Start("s2", t.TempDir(), "clean", false, nil))
	end = <-endCh
	require.NoError(t, end.Err)
	assert.False(t, e.Retry("s2", t.TempDir(), nil), "the clean turn cleared the failed one")
}
