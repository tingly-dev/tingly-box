package claude

import (
	"context"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// A recovery launch (empty prompt, ResumeInterruptedTurn) must inject no
// user message — the CLI replays the interrupted turn from its transcript —
// and must keep stdin open: an immediately-closed InitialInput channel would
// feed EOF and end the --print stream-json process before it recovers
// anything. Verified empirically against CLI 2.1.303.
func TestPrepare_EmptyPromptHoldsStdinOpen(t *testing.T) {
	d := NewDriver(Config{})
	d.SetCLIPath("/bin/true")
	d.SetForceAvailable(true)

	spec, err := d.Prepare(context.Background(), "", agentboot.ExecutionOptions{
		PermissionPromptTool: "stdio",
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.InitialInput == nil {
		t.Fatal("recovery launch has no InitialInput channel at all")
	}
	select {
	case msg, ok := <-spec.InitialInput:
		if ok {
			t.Fatalf("recovery launch injected a message: %v", msg)
		}
		t.Fatal("recovery launch's InitialInput closed immediately — stdin would EOF")
	case <-time.After(100 * time.Millisecond):
		// Still open and empty: correct.
	}

	// A normal launch still injects exactly one user message.
	spec, err = d.Prepare(context.Background(), "hello", agentboot.ExecutionOptions{
		PermissionPromptTool: "stdio",
	})
	if err != nil {
		t.Fatal(err)
	}
	msg, ok := <-spec.InitialInput
	if !ok {
		t.Fatal("normal launch produced no initial message")
	}
	if m, isMap := msg.(map[string]any); !isMap || m["type"] != "user" {
		t.Fatalf("normal launch's first message is not a user message: %v", msg)
	}
}

// ExecutionOptions.ResumeInterruptedTurn is how a host (the engine) asks for
// a recovery launch without knowing Claude Code's variable: the driver sets
// it last, over whatever opts.Env says, as the engine's own append did.
func TestPrepare_ResumeInterruptedTurnSetsTheEnv(t *testing.T) {
	d := NewDriver(Config{})
	d.SetCLIPath("/bin/true")
	d.SetForceAvailable(true)

	has := func(env []string) bool {
		found := false
		for _, kv := range env {
			switch kv {
			case EnvResumeInterruptedTurn + "=1":
				found = true
			case EnvResumeInterruptedTurn + "=0":
				found = false
			}
		}
		return found
	}
	spec, err := d.Prepare(context.Background(), "", agentboot.ExecutionOptions{
		ResumeInterruptedTurn: true,
		Env:                   []string{EnvResumeInterruptedTurn + "=0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !has(spec.Env) {
		t.Fatalf("a recovery launch's env lacks %s=1: %v", EnvResumeInterruptedTurn, spec.Env)
	}
	spec, err = d.Prepare(context.Background(), "hello", agentboot.ExecutionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if has(spec.Env) {
		t.Fatalf("an ordinary launch sets %s", EnvResumeInterruptedTurn)
	}
}
