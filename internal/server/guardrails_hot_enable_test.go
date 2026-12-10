package server

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/protocolserver"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestGuardrailsHotEnableAndDisable(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	s := &Server{config: cfg, guardrailsState: protocolserver.NewGuardrailsState(cfg)}
	s.guardrailsState.SetRef(&guardrails.Guardrails{})
	for _, enabled := range []bool{true, false, true} {
		require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionGuardrails, enabled))
		s.syncGuardrailsFromConfig()
		require.Equal(t, enabled, s.guardrailsState.Current().PolicyEngine() != nil)
		require.Equal(t, enabled, s.guardrailsState.EnabledForScenario("anthropic"))
	}
}
