package engine

import (
	"context"
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
)

func TestEngineSupport_IsTheAgents(t *testing.T) {
	if s := New(Config{Store: newMemStore()}).Support(context.Background()); len(s.Controls) != 0 {
		t.Fatalf("an engine without an agent supports %+v", s)
	}
	a := &enginetest.Agent{Script: func(*enginetest.Turn) error { return nil }}
	e := New(Config{Agent: a.Service(), Store: newMemStore()})
	s := e.Support(context.Background())
	if !s.Has(agentboot.ControlSideQuestion) || !s.Has(agentboot.ControlCompact) || !s.Insert {
		t.Fatalf("engine support = %+v, want the scripted Claude Code's", s)
	}
}
