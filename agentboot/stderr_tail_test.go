package agentboot_test

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

type exitCodeErr int

func (e exitCodeErr) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e exitCodeErr) ExitCode() int { return int(e) }

// inUseFactory exits like Claude Code given a --session-id it already has:
// the reason on stderr, no output, exit 1.
func inUseFactory() *process.FakeFactory {
	factory := process.NewFakeFactory()
	factory.OnStart = func(_ context.Context, spec process.LaunchSpec, h *process.FakeHandle) {
		go func() { _, _ = io.Copy(io.Discard, h.StdinR) }()
		go func() {
			_, _ = io.WriteString(spec.Stderr, "starting up\nError: Session ID 8889b3fb is already in use.\n")
			h.FinishOutput()
			h.SignalExit(exitCodeErr(1))
		}()
	}
	return factory
}

// A one-shot process that exits 1 says why: its stderr is in the error.
func TestRunner_ProcessErrorCarriesStderr(t *testing.T) {
	agent := claude.NewAgentWithFactory(claude.Config{}, inUseFactory())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	handle, err := agent.Execute(ctx, "hi", agentboot.ExecutionOptions{Stderr: io.Discard})
	require.NoError(t, err)
	for range handle.Events() {
	}
	_, waitErr := handle.Wait()

	var procErr *agentboot.ProcessError
	require.True(t, errors.As(waitErr, &procErr), "got %v", waitErr)
	assert.Equal(t, 1, procErr.ExitCode)
	assert.Contains(t, procErr.Stderr, "Session ID 8889b3fb is already in use.")
	assert.Contains(t, waitErr.Error(), "exited with code 1")
	assert.Contains(t, waitErr.Error(), "stderr: starting up | Error: Session ID 8889b3fb is already in use.")
}

// A persistent process that dies gives its stderr in the terminate reason.
func TestPersistentSession_TerminateReasonCarriesStderr(t *testing.T) {
	agent := claude.NewAgentWithFactory(claude.Config{}, inUseFactory())
	s, err := agent.Open(context.Background(), "hi", agentboot.ExecutionOptions{Stderr: io.Discard})
	require.NoError(t, err)
	var reason string
	for ev := range s.Events() {
		if st, ok := ev.(agentboot.SessionStateEvent); ok && st.State == agentboot.SessionStateTerminated {
			reason = st.Reason
		}
	}
	assert.True(t, strings.HasPrefix(reason, "process exited: exit status 1"), reason)
	assert.Contains(t, reason, "stderr: starting up | Error: Session ID 8889b3fb is already in use.")
}
