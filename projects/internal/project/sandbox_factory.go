package project

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/tingly-dev/agentboot"
	"github.com/tingly-dev/agentboot/process"
	"github.com/tingly-dev/tingly-box/sandbox"
)

// threadSandbox asks for a thread's process to run isolated: in the named
// runtime of the sandbox registry, under Policy. It rides in
// agentboot.ExecutionOptions.LaunchExtra (which agentboot carries untouched
// and which is part of the resident-process launch signature, so a change
// restarts the process) and sandboxFactory acts on it. agentboot itself knows
// nothing of sandboxes.
type threadSandbox struct {
	Runtime string         `json:"runtime"`
	Policy  sandbox.Policy `json:"policy"`
}

// setLaunchSandbox puts s into opts.LaunchExtra; nil clears it.
func setLaunchSandbox(opts *agentboot.ExecutionOptions, s *threadSandbox) error {
	if s == nil {
		opts.LaunchExtra = nil
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	opts.LaunchExtra = b
	return nil
}

// launchSandbox is the sandbox opts.LaunchExtra asks for, or nil for none.
func launchSandbox(raw json.RawMessage) (*threadSandbox, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s threadSandbox
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("sandbox: bad launch data: %w", err)
	}
	return &s, nil
}

// sandboxFactory starts a thread's process on the host, or, when its launch
// asks for one, inside a sandbox runtime. It fails closed: a launch that asks
// for a sandbox which cannot be given (sandbox.ErrUnavailable, a launch
// payload it cannot read) is refused, never run unsandboxed.
type sandboxFactory struct {
	host process.Factory
	// Stderr is the default for launches that bring none of their own.
	Stderr io.Writer
	// start runs a launch in a runtime; sandbox.Start unless a test replaces it.
	start func(ctx context.Context, runtime string, cmd sandbox.Cmd, p sandbox.Policy) (sandbox.Proc, error)
}

func newSandboxFactory() *sandboxFactory {
	return &sandboxFactory{host: process.NewOSExecFactory()}
}

func (f *sandboxFactory) Start(ctx context.Context, spec process.LaunchSpec) (process.Handle, error) {
	s, err := launchSandbox(spec.LaunchExtra)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return f.host.Start(ctx, spec)
	}
	if len(spec.Command) == 0 {
		return nil, fmt.Errorf("empty launch command")
	}
	// The environment is complete in a sandbox (nothing is inherited), so an
	// inherited one is spelled out.
	env := spec.Env
	if env == nil {
		env = os.Environ()
	}
	stderr := spec.Stderr
	if stderr == nil && f.Stderr != nil {
		stderr = f.Stderr
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	start := f.start
	if start == nil {
		start = sandbox.Start
	}
	proc, err := start(ctx, s.Runtime, sandbox.Cmd{Args: spec.Command, Env: env, Dir: spec.WorkDir, Stderr: stderr}, s.Policy)
	if err != nil {
		return nil, err
	}
	return proc, nil
}
