package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestServerWebtoolsRequireIndependentOptInAndStayOutOfProfiles(t *testing.T) {
	t.Setenv("SERPER_API_KEY", "")
	cfg := &typ.MCPRuntimeConfig{}
	save := func(_ string, value interface{}) error { cfg = value.(*typ.MCPRuntimeConfig); return nil }
	require.NoError(t, RegisterBuiltinTools(func() *typ.MCPRuntimeConfig { return cfg }, save))
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()
	var source *typ.MCPSourceConfig
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == "server-webtools" {
			source = &cfg.Sources[i]
		}
	}
	require.NotNil(t, source)
	require.False(t, typ.IsMCPSourceEnabled(*source))
	status, err := r.DiscoverSource(context.Background(), source.ID)
	require.NoError(t, err)
	require.Equal(t, "disabled", status.State)
	require.Len(t, status.Tools, 2, "disabled tools must remain discoverable without launching stdio")
	// No global switch: nothing is offered unless a rule selects it, and then
	// even with the source disabled.
	require.Empty(t, r.ListBuiltinServerToolsForInjection(context.Background()))
	require.False(t, r.HasBuiltinServerTools())
	fetch := typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName}
	injected := r.ListServerToolsForInjectionForFlags(context.Background(), fetch)
	require.Len(t, injected, 1)
	require.Equal(t, NormalizeToolName(source.ID, mcptools.BuiltinWebFetchToolName), injected[0].GetFunction().Name)
	require.Contains(t, r.ListCallableServerToolNamesForFlags(context.Background(), fetch), injected[0].GetFunction().Name)
	require.False(t, SourceUsage(*source).Client)
	for _, profile := range r.Routing(context.Background()).Profiles {
		for _, route := range profile.Sources {
			require.NotEqual(t, source.ID, route.ID)
		}
	}
	// DeepSeek is the default backend, so Search is injectable for a rule that
	// selects it even when no DeepSeek credential is configured.
	require.True(t, r.IsBuiltinServerToolAvailable(source.ID, mcptools.BuiltinWebSearchToolName))
	// An explicit Serper source still selects the Serper path; readiness resolves
	// a ${SERPER_API_KEY} reference without mutating the stored configuration.
	t.Setenv("SERPER_API_KEY", "process-key-is-not-configuration")
	source.Env["WEB_SEARCH_BACKEND"] = "serper"
	source.Env["SERPER_API_KEY"] = "${SERPER_API_KEY}"
	require.True(t, r.IsBuiltinServerToolAvailable(source.ID, mcptools.BuiltinWebSearchToolName))
	require.Equal(t, "${SERPER_API_KEY}", source.Env["SERPER_API_KEY"], "readiness must not mutate configured references")
	source.Env["SERPER_API_KEY"] = "configured-key"
	require.NoError(t, RegisterBuiltinTools(func() *typ.MCPRuntimeConfig { return cfg }, save))
	for _, s := range cfg.Sources {
		if s.ID == "server-webtools" {
			require.Equal(t, "configured-key", s.Env["SERPER_API_KEY"], "re-registering keeps the configured key")
		}
	}
}
