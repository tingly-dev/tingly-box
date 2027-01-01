package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestScenarioFlagHookSeesSuccessfulWrites(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()

	type call struct {
		flag  string
		value bool
	}
	var calls []call
	cfg.RegisterScenarioFlagHook(func(scenario typ.RuleScenario, flag string, value bool) {
		require.Equal(t, typ.ScenarioGlobal, scenario)
		// The hook runs after the lock is released, so it may read config.
		require.Equal(t, value, cfg.GetScenarioFlag(scenario, flag))
		calls = append(calls, call{flag, value})
	})
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionInfer, true))
	require.Error(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, "no_such_flag", true))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionInfer, false))
	require.Equal(t, []call{{constant.ExtensionInfer, true}, {constant.ExtensionInfer, false}}, calls)
}
