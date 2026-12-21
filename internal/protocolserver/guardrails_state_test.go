package protocolserver

import (
	"path/filepath"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
)

// TestGuardrailsState_SetCarriesOverHistory pins the swap semantics
// GuardrailsState inherited from root *Server: when a new runtime arrives
// without a history store, it must carry over from the previous runtime so
// an admin-triggered policy reload doesn't wipe evaluation history.
func TestGuardrailsState_SetCarriesOverHistory(t *testing.T) {
	g := NewGuardrailsState(&config.Config{ConfigDir: filepath.Join(t.TempDir(), "sub")})

	history := guardrailsutils.NewStore(10, "")

	prev := &guardrails.Guardrails{}
	prev.SetHistoryStore(history)
	g.SetRef(prev)

	// New runtime carries no history — it must survive.
	g.Set(&guardrails.Guardrails{}, "test reload")

	got := g.Current()
	if got == nil {
		t.Fatal("Current() = nil after Set")
	}
	if got.HistoryStore() != history {
		t.Error("history store did not carry over from previous runtime")
	}
}

// TestGuardrailsState_NilSafety pins that a nil *GuardrailsState (bare
// handlers in tests construct Deps without one) never panics.
func TestGuardrailsState_NilSafety(t *testing.T) {
	var g *GuardrailsState
	if g.Current() != nil {
		t.Error("nil state Current() must return nil")
	}
	g.SetRef(&guardrails.Guardrails{}) // must not panic
	if g.EnabledForScenario("claude_code") {
		t.Error("nil state EnabledForScenario must be false")
	}
}
