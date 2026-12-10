package design

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/claude/fixture"
)

type approvalPrompter struct {
	calls int
	denyPrompter
}

func (p *approvalPrompter) OnApproval(context.Context, agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	p.calls++
	return agentboot.ApprovalResponse{Approved: true}, nil
}

// Exercise the real agentboot Driver/Transport/Runner path. Only the external
// process is replaced by agentboot's shared wire-protocol fixture.
func TestAgentbootToStagedWriteback(t *testing.T) {
	cwd := t.TempDir()
	service, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	script := fixture.Script{
		fixture.System("design-session", cwd),
		fixture.PermissionRequest("approval-1", "Read", map[string]any{"file_path": "canvas.json"}),
		fixture.AssistantText(`{"title":"agent proposal"}`),
		fixture.Result(true),
	}
	service.RegisterAgent(agentboot.AgentTypeClaude, claude.NewAgentWithFactory(claude.Config{}, fixture.Factory(script)))
	app := newTestApp(t, Options{Agents: service})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	prompter := &approvalPrompter{}
	var messages int
	result, err := app.RunAgent(ctx, agentboot.RunRequest{ProjectPath: cwd, Prompt: "propose a title"}, prompter, func(any) { messages++ })
	if err != nil || !result.IsSuccess() || prompter.calls != 1 || messages == 0 {
		t.Fatalf("agent pipeline: %+v approvals=%d messages=%d err=%v", result, prompter.calls, messages, err)
	}
	req := evaluation(`design.writeback(input); return input;`)
	req.Input = json.RawMessage(result.TextOutput())
	staged, err := app.Evaluate(ctx, req)
	if err != nil || staged.Writeback == nil {
		t.Fatalf("staging: %+v %v", staged, err)
	}
	if _, err := app.Read(ctx, req.Target); !errors.Is(err, ErrNotFound) {
		t.Fatalf("agent/staging wrote document: %v", err)
	}
	document, err := app.Commit(ctx, *staged.Writeback)
	if err != nil || string(document.Payload) != `{"title":"agent proposal"}` {
		t.Fatalf("commit: %+v %v", document, err)
	}
}
