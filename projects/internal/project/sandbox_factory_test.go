package project

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/agentboot"
	"github.com/tingly-dev/agentboot/process"
	"github.com/tingly-dev/tingly-box/sandbox"
)

type fakeProc struct{ done chan struct{} }

func (fakeProc) Stdin() io.WriteCloser   { return nil }
func (fakeProc) Stdout() io.ReadCloser   { return nil }
func (fakeProc) Wait() error             { return nil }
func (fakeProc) Kill() error             { return nil }
func (p fakeProc) Done() <-chan struct{} { return p.done }

type recordingHost struct{ specs []process.LaunchSpec }

func (h *recordingHost) Start(_ context.Context, spec process.LaunchSpec) (process.Handle, error) {
	h.specs = append(h.specs, spec)
	return fakeProc{}, nil
}

func launchExtra(t *testing.T, s *threadSandbox) []byte {
	t.Helper()
	var opts agentboot.ExecutionOptions
	require.NoError(t, setLaunchSandbox(&opts, s))
	return opts.LaunchExtra
}

func TestSandboxFactoryRunsPlainWithoutLaunchExtra(t *testing.T) {
	host := &recordingHost{}
	f := &sandboxFactory{host: host, start: func(context.Context, string, sandbox.Cmd, sandbox.Policy) (sandbox.Proc, error) {
		t.Fatal("a launch without a sandbox must not reach a runtime")
		return nil, nil
	}}
	for _, extra := range [][]byte{nil, []byte("null")} {
		_, err := f.Start(context.Background(), process.LaunchSpec{Command: []string{"claude"}, LaunchExtra: extra})
		require.NoError(t, err)
	}
	assert.Len(t, host.specs, 2)
}

func TestSandboxFactoryRoutesAPolicyThroughSandboxStart(t *testing.T) {
	host := &recordingHost{}
	var gotRuntime string
	var gotCmd sandbox.Cmd
	var gotPolicy sandbox.Policy
	f := &sandboxFactory{host: host, start: func(_ context.Context, rt string, c sandbox.Cmd, p sandbox.Policy) (sandbox.Proc, error) {
		gotRuntime, gotCmd, gotPolicy = rt, c, p
		return fakeProc{}, nil
	}}
	pol := sandbox.Policy{Network: sandbox.Network{Level: sandbox.NetworkInternet}}
	spec := process.LaunchSpec{
		Command: []string{"claude", "-p"}, WorkDir: "/w", Env: []string{"A=1"},
		LaunchExtra: launchExtra(t, &threadSandbox{Runtime: "bwrap", Policy: pol}),
	}

	var stderr bytes.Buffer
	spec.Stderr = &stderr
	_, err := f.Start(context.Background(), spec)
	require.NoError(t, err)
	assert.Empty(t, host.specs, "a sandboxed launch never runs on the host")
	assert.Equal(t, "bwrap", gotRuntime)
	assert.Equal(t, []string{"claude", "-p"}, gotCmd.Args)
	assert.Equal(t, []string{"A=1"}, gotCmd.Env)
	assert.Equal(t, "/w", gotCmd.Dir)
	assert.Same(t, &stderr, gotCmd.Stderr, "the launch's own stderr wins")
	assert.Equal(t, sandbox.NetworkInternet, gotPolicy.Network.Level)

	// nil env is spelled out; stderr falls back to the factory's, then os.Stderr.
	var def bytes.Buffer
	f.Stderr = &def
	spec.Env, spec.Stderr = nil, nil
	_, err = f.Start(context.Background(), spec)
	require.NoError(t, err)
	assert.Equal(t, os.Environ(), gotCmd.Env)
	assert.Same(t, &def, gotCmd.Stderr)
	f.Stderr = nil
	_, err = f.Start(context.Background(), spec)
	require.NoError(t, err)
	assert.Same(t, os.Stderr, gotCmd.Stderr)
}

func TestSandboxFactoryFailsClosed(t *testing.T) {
	host := &recordingHost{}
	// The real sandbox.Start: a runtime this build does not ship is
	// unavailable, and the launch must not fall back to the host.
	f := &sandboxFactory{host: host}
	h, err := f.Start(context.Background(), process.LaunchSpec{
		Command:     []string{"claude"},
		LaunchExtra: launchExtra(t, &threadSandbox{Runtime: "no-such-runtime"}),
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, sandbox.ErrUnavailable), "got %v", err)
	assert.Nil(t, h, "no handle, not even a typed nil")
	assert.Empty(t, host.specs)

	// A runtime that refuses the policy.
	f.start = func(context.Context, string, sandbox.Cmd, sandbox.Policy) (sandbox.Proc, error) {
		return nil, sandbox.ErrUnavailable
	}
	h, err = f.Start(context.Background(), process.LaunchSpec{Command: []string{"claude"}, LaunchExtra: launchExtra(t, &threadSandbox{Runtime: "bwrap"})})
	assert.ErrorIs(t, err, sandbox.ErrUnavailable)
	assert.Nil(t, h)
	assert.Empty(t, host.specs)

	// Launch data it cannot read is refused too, not ignored.
	_, err = f.Start(context.Background(), process.LaunchSpec{Command: []string{"claude"}, LaunchExtra: []byte(`{"runtime":`)})
	require.Error(t, err)
	assert.Empty(t, host.specs)
}

// A policy change must change LaunchExtra (agentboot restarts a resident
// process whose launch signature changed), and an unchanged one must not.
func TestLaunchExtraChangesWithThePolicy(t *testing.T) {
	a := &threadSandbox{Runtime: "bwrap", Policy: sandbox.Policy{Network: sandbox.Network{Level: sandbox.NetworkInternet}}}
	same := &threadSandbox{Runtime: "bwrap", Policy: sandbox.Policy{Network: sandbox.Network{Level: sandbox.NetworkInternet}}}
	other := &threadSandbox{Runtime: "bwrap", Policy: sandbox.Policy{Network: sandbox.Network{Level: sandbox.NetworkAllowlist}}}
	moved := &threadSandbox{Runtime: "other", Policy: a.Policy}

	assert.Equal(t, launchExtra(t, a), launchExtra(t, same))
	assert.NotEqual(t, launchExtra(t, a), launchExtra(t, other))
	assert.NotEqual(t, launchExtra(t, a), launchExtra(t, moved))
	assert.NotEqual(t, launchExtra(t, a), launchExtra(t, nil), "leaving the sandbox restarts too")
}
