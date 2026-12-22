package agentboot_test

import (
	"context"
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// bareTransport has none of the optional transport interfaces.
type bareTransport struct{}

func (bareTransport) Classify(protocol.Event) (agentboot.EventKind, agentboot.StreamEvent) {
	return agentboot.EventKindIgnore, nil
}
func (bareTransport) AccumulateMessage(protocol.Event) []any { return nil }
func (bareTransport) EncodeControlResponse(string, agentboot.ControlResponse, map[string]any) any {
	return nil
}
func (bareTransport) EncodeUserMessage(string) any                   { return nil }
func (bareTransport) SetExecutionContext(agentboot.ExecutionContext) {}

// interruptOnly encodes only an interrupt and reads no answers.
type interruptOnly struct{ bareTransport }

func (interruptOnly) EncodeControlRequest(_ string, req agentboot.ControlRequest) any {
	if _, ok := req.(agentboot.InterruptRequest); ok {
		return map[string]any{"interrupt": true}
	}
	return nil
}

func TestTransportSupport_ReadsTheOptionalInterfaces(t *testing.T) {
	if s := agentboot.TransportSupport(bareTransport{}); len(s.Controls) != 0 || s.Insert {
		t.Fatalf("a bare transport supports %+v, want nothing", s)
	}
	s := agentboot.TransportSupport(interruptOnly{})
	if !s.Has(agentboot.ControlInterrupt) {
		t.Fatalf("support %+v lacks interrupt", s)
	}
	// set_model waits for the agent's answer: an encoder alone is not enough.
	if s.Has(agentboot.ControlSetModel) || s.Has(agentboot.ControlSideQuestion) || s.Insert {
		t.Fatalf("support %+v claims more than the transport can do", s)
	}
}

// plainAgent is an agent with no optional capability at all.
type plainAgent struct{}

func (plainAgent) Execute(context.Context, string, agentboot.ExecutionOptions) (agentboot.ExecutionHandle, error) {
	return nil, nil
}
func (plainAgent) IsAvailable() bool         { return true }
func (plainAgent) Type() agentboot.AgentType { return "plain" }

type compactingAgent struct{ plainAgent }

func (compactingAgent) CompactPrompt(string) string { return "/compact" }

func TestAgentServiceSupport_FallsBackToTheAgentsCapabilities(t *testing.T) {
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	svc.RegisterAgent("plain", plainAgent{})
	svc.RegisterAgent("compacting", compactingAgent{})

	s, err := svc.Support(context.Background(), "plain")
	if err != nil || len(s.Controls) != 0 || len(s.Events) != 0 {
		t.Fatalf("plain agent support = %+v, %v; want none", s, err)
	}
	s, err = svc.Support(context.Background(), "compacting")
	if err != nil || !s.Has(agentboot.ControlCompact) || !s.Emits(agentboot.EventCompact) {
		t.Fatalf("compacting agent support = %+v, %v; want compact", s, err)
	}
	if _, err := svc.Support(context.Background(), "nobody"); err == nil {
		t.Fatal("an unknown agent type has support")
	}
}
