package engine

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
)

// Resuming a session that no longer exists must not fail the thread: the
// engine starts a fresh session with the same prompt, once.
func TestRunTurnStartsFreshWhenTheResumedSessionIsGone(t *testing.T) {
	var resumes []bool
	e, _, rec := newScripted(t, func(turn *enginetest.Turn) error {
		resumes = append(resumes, turn.Opts.Resume)
		if turn.Opts.Resume {
			return errors.New("No conversation found with session ID " + turn.Opts.SessionID)
		}
		turn.Say("fresh", 1, 1)
		return nil
	}, nil)

	require.True(t, e.Start("s1", t.TempDir(), "hello", true, nil))
	end := rec.wait(t)
	require.NoError(t, end.Err, "a missing session must be recovered by a fresh launch")
	assert.Equal(t, []bool{true, false}, resumes, "exactly one relaunch without resume")
}

// The fresh launch is the last attempt: an error there is surfaced, not
// retried into a loop.
func TestRunTurnFreshLaunchAfterMissingSessionFailsOnce(t *testing.T) {
	var resumes []bool
	e, _, rec := newScripted(t, func(turn *enginetest.Turn) error {
		resumes = append(resumes, turn.Opts.Resume)
		if turn.Opts.Resume {
			return errors.New("No conversation found with session ID " + turn.Opts.SessionID)
		}
		return errors.New("upstream unavailable")
	}, nil)

	require.True(t, e.Start("s1", t.TempDir(), "hello", true, nil))
	end := rec.wait(t)
	require.Error(t, end.Err)
	assert.Equal(t, []bool{true, false}, resumes, "one fallback launch, then stop")
}

// The persistent (resident process) path makes the same fallback.
func TestRunPersistentTurnStartsFreshWhenTheResumedSessionIsGone(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{errorResult: "No conversation found with session ID s1"},
		{}, // the fresh launch completes the turn
	}}
	e, endCh := newPersistentRetryEngine(t, agent)

	require.True(t, e.Start("s1", t.TempDir(), "hello", true, nil))
	end := <-endCh
	require.NoError(t, end.Err, "a missing session must be recovered by a fresh launch")

	agent.mu.Lock()
	defer agent.mu.Unlock()
	require.Len(t, agent.openOpts, 2)
	assert.True(t, agent.openOpts[0].Resume, "the first launch resumes")
	assert.False(t, agent.openOpts[1].Resume, "the fallback starts a fresh session")
}
