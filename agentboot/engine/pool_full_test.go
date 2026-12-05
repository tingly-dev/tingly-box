package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
)

// cliLikeAgent models how Claude Code treats --session-id: a process given a
// prompt writes the session's transcript at once, and any later launch with
// the same id and no --resume exits 1 with "Session ID … is already in use".
// Its persistent sessions stay mid-turn until release is closed.
type cliLikeAgent struct {
	enginetest.Agent
	release chan struct{}

	mu    sync.Mutex
	used  map[string]bool
	opens []string
}

func newCLILikeAgent() *cliLikeAgent {
	a := &cliLikeAgent{release: make(chan struct{}), used: map[string]bool{}}
	a.Script = func(t *enginetest.Turn) error {
		t.Say("one-shot ok", 1, 1)
		return nil
	}
	return a
}

func (a *cliLikeAgent) claim(opts agentboot.ExecutionOptions) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.used[opts.SessionID] && !opts.Resume {
		return &agentboot.ProcessError{AgentType: agentboot.AgentTypeClaude, ExitCode: 1, Err: errors.New("exit status 1"),
			Stderr: fmt.Sprintf("Error: Session ID %s is already in use.", opts.SessionID)}
	}
	a.used[opts.SessionID] = true
	return nil
}

func (a *cliLikeAgent) Execute(ctx context.Context, prompt string, opts agentboot.ExecutionOptions) (agentboot.ExecutionHandle, error) {
	if err := a.claim(opts); err != nil {
		return nil, err
	}
	return a.Agent.Execute(ctx, prompt, opts)
}

func (a *cliLikeAgent) Open(_ context.Context, _ string, opts agentboot.ExecutionOptions) (agentboot.PersistentSession, error) {
	if err := a.claim(opts); err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.opens = append(a.opens, opts.SessionID)
	a.mu.Unlock()
	return newFakePersistentSession(fakePersistentScript{hold: a.release}), nil
}

func (a *cliLikeAgent) opened() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.opens...)
}

// With every pooled process mid-turn, a new session's first turn must still
// run (one-shot, outside the pool) instead of failing with the CLI's exit 1:
// the pool's room is claimed before a process is launched, so nothing takes
// the session id the one-shot fallback then launches with.
func TestRunPersistentTurn_PoolFullFallsBackWithoutReusingTheSessionID(t *testing.T) {
	agent := newCLILikeAgent()
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	require.NoError(t, err)
	svc.RegisterAgent(agentboot.AgentTypeClaude, agent)
	ends := make(chan struct {
		id  string
		end TurnEnd
	}, 4)
	e := New(Config{
		Agent: svc,
		Store: newMemStore(),
		Pool:  pool.New(pool.Config{MaxSessions: 1, IdleTimeout: time.Minute}),
		OnTurnEnd: func(id string, end TurnEnd) {
			ends <- struct {
				id  string
				end TurnEnd
			}{id, end}
		},
	})
	t.Cleanup(func() {
		close(agent.release)
		e.Shutdown(context.Background())
	})

	require.True(t, e.Start("busy", t.TempDir(), "long task", false, nil))
	require.Eventually(t, func() bool { return len(agent.opened()) == 1 }, 2*time.Second, 5*time.Millisecond)

	require.True(t, e.Start("new", t.TempDir(), "hello", false, nil))
	select {
	case got := <-ends:
		require.Equal(t, "new", got.id)
		require.NoError(t, got.end.Err, "a full pool must not fail the turn")
	case <-time.After(5 * time.Second):
		t.Fatal("the new session's turn never ended")
	}
	assert.Equal(t, []string{"busy"}, agent.opened(), "no persistent process may be launched for a session the pool has no room for")
	require.Len(t, agent.Launches(), 1)
	assert.Equal(t, "new", agent.Launches()[0].SessionID)
}
