package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Design is on by default: a switch nobody set reads as on, in the global
// scenario only, and a saved choice (off included) wins over the default
// and survives a reload. The other power-ups stay off until turned on.
func TestDesignFlagDefaultsOn(t *testing.T) {
	dir := t.TempDir()
	cfg, err := NewConfig(WithConfigDir(dir))
	require.NoError(t, err)

	assert.True(t, cfg.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign), "fresh install: Design on")
	assert.False(t, cfg.HasScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign), "the default is not written to the config")
	assert.False(t, cfg.GetScenarioFlag(typ.ScenarioClaudeCode, constant.ExtensionDesign), "the default is global only")
	for name := range constant.KnownExtensionBoolFlags {
		if name != constant.ExtensionDesign {
			assert.False(t, cfg.GetScenarioFlag(typ.ScenarioGlobal, name), name)
		}
	}

	// A global scenario entry that holds other switches but not Design.
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionProjects, true))
	assert.True(t, cfg.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign))

	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign, false))
	assert.False(t, cfg.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign), "turned off: off")

	reloaded, err := NewConfig(WithConfigDir(dir))
	require.NoError(t, err)
	assert.False(t, reloaded.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign), "an upgrade keeps a user's off")

	require.NoError(t, reloaded.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign, true))
	assert.True(t, reloaded.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign))
}
