package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func newMCPMigrationConfig(t *testing.T) *Config {
	t.Helper()
	c, err := NewConfig(WithConfigDir(t.TempDir()), WithDisableMigration(), WithDisableBuiltIn())
	require.NoError(t, err)
	return c
}

func TestMigrateRemoveAdvisorConfigOnce_RemovesSourceAndPolicy(t *testing.T) {
	c := newMCPMigrationConfig(t)
	require.NoError(t, c.SetToolConfig(ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{
			ID: "advisor", Transport: "advisor", Enabled: typ.BoolPtr(true), Visibility: typ.ToolVisibilityServer,
			Tools:        []string{"advisor"},
			ToolPolicies: map[string]typ.MCPToolPolicy{"advisor": {Enabled: typ.BoolPtr(true)}},
		},
		// A second source must survive untouched.
		{ID: "keep", Enabled: typ.BoolPtr(true), ToolPolicies: map[string]typ.MCPToolPolicy{"advisor": {Enabled: typ.BoolPtr(true)}}},
	}}))

	require.True(t, migrateRemoveAdvisorConfigOnce(c))
	got := c.GetMCPRuntimeConfig()
	require.NotNil(t, got)
	require.Len(t, got.Sources, 1, "the advisor source is removed, the unrelated one survives")
	require.Equal(t, "keep", got.Sources[0].ID)
	_, kept := got.Sources[0].ToolPolicies["advisor"]
	require.False(t, kept, "the advisor tool policy is removed from every source")

	// Idempotent: the marker prevents a second run.
	require.False(t, migrateRemoveAdvisorConfigOnce(c))
}

func TestMigrateRemoveAdvisorConfigOnce_NoAdvisorSource(t *testing.T) {
	c := newMCPMigrationConfig(t)
	require.NoError(t, c.SetToolConfig(ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{ID: "keep"}}}))

	require.True(t, migrateRemoveAdvisorConfigOnce(c))
	got := c.GetMCPRuntimeConfig()
	require.Len(t, got.Sources, 1)
	require.Equal(t, "keep", got.Sources[0].ID)
}

func TestRetireDefaultMCPProfileOnce_FoldsWithoutConflict(t *testing.T) {
	c := newMCPMigrationConfig(t)
	sourceID := "src-3f2a9c1e"
	offTool := coretool.NormalizeToolName(sourceID, "write_file")
	require.NoError(t, c.SetToolConfig(ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{
		Sources: []typ.MCPSourceConfig{{
			ID: sourceID, Enabled: typ.BoolPtr(true),
			ToolPolicies: map[string]typ.MCPToolPolicy{"write_file": {Enabled: typ.BoolPtr(true)}},
		}},
		Profiles: []typ.MCPProfile{
			{ID: typ.MCPDefaultProfileID, Enabled: typ.BoolPtr(false), Tools: []typ.MCPProfileTool{{Name: offTool, Enabled: typ.BoolPtr(false)}}},
			{ID: "prof-1", Name: "Narrow", Tools: []typ.MCPProfileTool{{Name: coretool.NormalizeToolName(sourceID, "read_file")}}},
		},
	}))

	require.True(t, retireDefaultMCPProfileOnce(c))
	got := c.GetMCPRuntimeConfig()
	require.NotNil(t, got.DefaultEndpointEnabled)
	require.False(t, *got.DefaultEndpointEnabled, "the Default endpoint-off switch is preserved")
	require.Len(t, got.Profiles, 1)
	require.Equal(t, "prof-1", got.Profiles[0].ID)
	require.Empty(t, got.DefaultRetirementConflicts)
	require.False(t, *got.Sources[0].ToolPolicies["write_file"].Enabled, "the exception folds into the global tool policy")
}

func TestRetireDefaultMCPProfileOnce_ConflictKeepsToolGlobal(t *testing.T) {
	c := newMCPMigrationConfig(t)
	sourceID := "src-3f2a9c1e"
	offTool := coretool.NormalizeToolName(sourceID, "write_file")
	require.NoError(t, c.SetToolConfig(ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{
		Sources: []typ.MCPSourceConfig{{
			ID: sourceID, Enabled: typ.BoolPtr(true),
			ToolPolicies: map[string]typ.MCPToolPolicy{"write_file": {Enabled: typ.BoolPtr(true)}},
		}},
		Profiles: []typ.MCPProfile{
			{ID: typ.MCPDefaultProfileID, Tools: []typ.MCPProfileTool{{Name: offTool, Enabled: typ.BoolPtr(false)}}},
			// This custom profile re-enables the tool; folding it off globally
			// would silently remove it there, so it must stay available.
			{ID: "prof-1", Name: "Writes", Tools: []typ.MCPProfileTool{{Name: offTool, Enabled: typ.BoolPtr(true)}}},
		},
	}))

	require.True(t, retireDefaultMCPProfileOnce(c))
	got := c.GetMCPRuntimeConfig()
	require.Len(t, got.Profiles, 1)
	require.Equal(t, []string{offTool}, got.DefaultRetirementConflicts)
	require.True(t, *got.Sources[0].ToolPolicies["write_file"].Enabled, "a conflicting tool stays globally available")
}
