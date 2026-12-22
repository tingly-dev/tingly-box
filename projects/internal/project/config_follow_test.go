package project

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// mutableEnv is a host whose thread environment can change mid-test.
type mutableEnv struct {
	mu  sync.Mutex
	env []string
}

func (e *mutableEnv) ThreadEnv(context.Context) ([]string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.env...), "default-model"
}

func (e *mutableEnv) Models(context.Context) ([]Model, error) { return nil, nil }

func (e *mutableEnv) set(env ...string) {
	e.mu.Lock()
	e.env = env
	e.mu.Unlock()
}

func liveThreadsWithHost(t *testing.T, fc *fakeClaude, host ThreadEnv) *testFixture {
	t.Helper()
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	require.NoError(t, err)
	svc.RegisterAgent(agentboot.AgentTypeClaude, claude.NewAgentWithFactory(claude.Config{}, fc.factory))
	return newFixtureWithHost(t, &enginetest.Agent{}, Agents{Service: svc, Pool: pool.New(pool.Config{})}, host)
}

// residentThreadAfterATurn runs one turn on a resident process and leaves the
// thread idle, its turn fully settled. It returns the thread.
func residentThreadAfterATurn(t *testing.T, f *testFixture, fc *fakeClaude) *db.Thread {
	t.Helper()
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Follow config", Task: "Do it"})
	require.NoError(t, err)
	fc.next(t)
	fc.endTurn(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	// The idle status is written from the engine's turn-end callback, while
	// the engine still counts the session as settling (busy for a restart).
	// Wait for the engine itself to be done with the turn.
	require.Eventually(t, func() bool { return !f.threads.stateOf(th.ID).Settling }, 5*time.Second, 5*time.Millisecond,
		"the turn's end settles")
	require.NotEqual(t, engine.ProcessNone, f.threads.stateOf(th.ID).Process, "the turn leaves a resident process")
	return th
}

// A changed host configuration reaches an idle resident process without
// waiting for the next turn: a launch-time change (env) closes it once there
// is no work to lose, so the next turn opens with the new configuration.
func TestThreadFollowsAHostConfigurationChange(t *testing.T) {
	fc := newFakeClaude(t)
	env := &mutableEnv{env: []string{"ANTHROPIC_BASE_URL=http://gw1"}}
	f := liveThreadsWithHost(t, fc, env)
	th := residentThreadAfterATurn(t, f, fc)

	env.set("ANTHROPIC_BASE_URL=http://gw2")
	f.threads.refreshLaunch(context.Background(), th.ID)

	assert.Equal(t, engine.ProcessNone, f.threads.stateOf(th.ID).Process,
		"an idle process with no background work is closed so the next turn starts with the new config")
	assert.Len(t, fc.factory.Starts(), 1)
}

// A thread's own model change is a live control: it reaches the resident
// process straight away, without a restart.
func TestThreadModelChangeReachesTheResidentProcess(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th := residentThreadAfterATurn(t, f, fc)

	_, err := f.threads.SetModel(context.Background(), th.ID, "m2")
	require.NoError(t, err)

	req := fc.nextControl(t, "set_model")
	assert.Equal(t, "m2", req["model"])
	assert.Len(t, fc.factory.Starts(), 1, "a live model change must not restart the process")
	assert.Equal(t, "m2", f.threads.stateOf(th.ID).Model)
}

// Stop is an interrupt, not a kill: the turn ends and the same process takes
// the next message without a relaunch.
func TestStopKeepsTheProcessForTheNextTurn(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Stop me", Task: "Do it"})
	require.NoError(t, err)
	fc.next(t)

	f.threads.Stop(th.ID, Source{})
	fc.nextControl(t, "interrupt")
	fc.endTurn(t, "stopped")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)

	_, err = f.threads.Send(context.Background(), th.ID, "again", Source{}, nil)
	require.NoError(t, err)
	fc.next(t)
	fc.endTurn(t, "second")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Len(t, fc.factory.Starts(), 1, "the stopped thread's process survived and took the next turn")
}

func TestResetThreadModelsDuringTurn(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(t.Context(), f.project, StartSpec{Task: "do it"})
	require.NoError(t, err)
	fc.next(t)
	f.project.ThreadModel = "new"
	require.NoError(t, f.store.SaveProject(f.project))
	_, err = f.threads.ResetThreadModels(f.project.ID, &db.ThreadModelReset{Affected: 1, Model: "new"})
	require.NoError(t, err)
	require.True(t, f.threads.Running(th.ID))
	fc.endTurn(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err = f.threads.Send(t.Context(), th.ID, "again", Source{}, nil)
	require.NoError(t, err)
	fc.next(t)
	assert.Equal(t, "new", fc.nextControl(t, "set_model")["model"])
	fc.endTurn(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}
