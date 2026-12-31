package protocolserver

import (
	"testing"

	"github.com/tingly-dev/spii"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
)

func aliasOf(t *testing.T, st *GuardrailsState) string {
	t.Helper()
	st.SetRef(&guardrails.Guardrails{})
	an := st.Current().Anonymizer()
	if an == nil {
		t.Fatal("runtime has no anonymizer")
	}
	out, _, err := an.Anonymize("mail alice@example.com", spii.NewMapping())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The alias key lives on the state, not in process-global storage: two states
// with different keys coexist, and equal keys agree.
func TestGuardrailsStateAliasKeyIsPerState(t *testing.T) {
	a1 := aliasOf(t, NewGuardrailsState(&config.Config{PIIAliasKey: "key-a"}))
	b := aliasOf(t, NewGuardrailsState(&config.Config{PIIAliasKey: "key-b"}))
	a2 := aliasOf(t, NewGuardrailsState(&config.Config{PIIAliasKey: "key-a"}))
	if a1 != a2 || a1 == b {
		t.Fatalf("a1=%q a2=%q b=%q", a1, a2, b)
	}
}

func TestGuardrailsStateWithoutKeyHasNoAnonymizer(t *testing.T) {
	st := NewGuardrailsState(&config.Config{})
	st.SetRef(&guardrails.Guardrails{})
	if st.Current().Anonymizer() != nil {
		t.Fatal("expected nil anonymizer (random-alias fallback)")
	}
}
