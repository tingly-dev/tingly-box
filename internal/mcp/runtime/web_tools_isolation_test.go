package runtime

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// unsetProcessEnv removes name from the process environment for the test while
// still restoring any developer value afterwards.
func unsetProcessEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	require.NoError(t, os.Unsetenv(name))
}

// An unresolved ${SERPER_API_KEY} reference belongs to Search's backend only. It
// must not make Fetch unready, un-injectable, or rejected on call, while Search
// stays unavailable until the key resolves.
func TestUnresolvedSearchKeyDoesNotBlockFetchReadiness(t *testing.T) {
	unsetProcessEnv(t, "SERPER_API_KEY")
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(false), Command: "unused",
		Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env: map[string]string{
			"SERPER_API_KEY":     "${SERPER_API_KEY}",
			"WEB_SEARCH_BACKEND": "serper",
			"WEB_FETCH_BACKEND":  "jina",
		},
	}}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()

	fetchFlags := typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName}
	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName))
	injected := r.ListServerToolsForInjectionForFlags(context.Background(), fetchFlags)
	require.Len(t, injected, 1, "Fetch must inject without a usable search key")
	require.Equal(t, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), injected[0].GetFunction().Name)

	require.False(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName),
		"Search must stay unavailable while its credential reference is unresolved")
	require.Empty(t, r.ListServerToolsForInjectionForFlags(context.Background(), typ.RuleFlags{WebTool: mcptools.BuiltinWebSearchToolName}))

	status, err := r.DiscoverSource(context.Background(), mcptools.ServerWebtoolsSourceID)
	require.NoError(t, err)
	for _, tool := range status.Tools {
		require.NotNil(t, tool.Ready)
		require.Equal(t, tool.Name == mcptools.BuiltinWebFetchToolName, *tool.Ready, tool.Name)
	}

	_, err = r.CallTool(typ.WithRuleFlags(context.Background(), typ.RuleFlags{WebTool: mcptools.BuiltinWebSearchToolName}),
		NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.ErrorContains(t, err, "disabled or not configured")
	require.Equal(t, "${SERPER_API_KEY}", cfg.Sources[0].Env["SERPER_API_KEY"], "readiness must not mutate the stored config")
}

// Through the real builtin subprocess: Fetch executes and returns content with
// an unresolved Search credential, for both a disabled (on-demand) source and
// an enabled source whose env validation previously rejected the whole source.
func TestUnresolvedSearchKeyDoesNotBlockFetchExecution(t *testing.T) {
	unsetProcessEnv(t, "SERPER_API_KEY")
	bin := buildBuiltinWebtools(t)
	var auths []string
	upstream := deepseekFixture(t, &auths)
	for _, enabled := range []bool{false, true} {
		name := map[bool]string{false: "on-demand", true: "enabled"}[enabled]
		t.Run(name, func(t *testing.T) {
			cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
				ID: mcptools.ServerWebtoolsSourceID, Command: bin, Transport: "stdio",
				Enabled: typ.BoolPtr(enabled), Tools: mcptools.DefaultBuiltinWebtoolNames(),
				Env: map[string]string{
					"SERPER_API_KEY":     "${SERPER_API_KEY}",
					"WEB_SEARCH_BACKEND": "serper",
					"WEB_FETCH_BACKEND":  "deepseek",
					"DEEPSEEK_API_KEY":   "direct-key",
					"DEEPSEEK_BASE_URL":  upstream.URL,
				},
			}}}
			r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
			defer r.Close()

			ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName})
			out, err := r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://example.com"}`)
			require.NoError(t, err)
			require.False(t, out.IsError)
			require.Contains(t, out.FirstText(), "page markdown")

			searchCtx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{WebTool: mcptools.BuiltinWebSearchToolName})
			_, err = r.CallTool(searchCtx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
			require.ErrorContains(t, err, "disabled or not configured")
		})
	}
	require.Equal(t, []string{"Bearer direct-key", "Bearer direct-key"}, auths)
}

// Isolation is limited to env refs the selected tool does not consume: its own
// backend selection still has to resolve, and unrelated MCP sources keep the
// strict source-wide validation.
func TestUnresolvedRequiredConfigStillValidated(t *testing.T) {
	unsetProcessEnv(t, "TINGLY_MISSING_WEB_FETCH_BACKEND")
	webtoolsCfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(true), Command: "unused",
		Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env: map[string]string{
			"SERPER_API_KEY":     "${SERPER_API_KEY}",
			"WEB_SEARCH_BACKEND": "serper",
			"WEB_FETCH_BACKEND":  "${TINGLY_MISSING_WEB_FETCH_BACKEND}",
		},
	}}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return webtoolsCfg })
	defer r.Close()
	require.False(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName),
		"an unresolved fetch backend selector must keep Fetch unready")
	_, err := r.CallTool(typ.WithRuleFlags(context.Background(), typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName}),
		NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://example.com"}`)
	require.ErrorContains(t, err, "disabled or not configured")

	customCfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: "custom", Enabled: typ.BoolPtr(true), Transport: "stdio", Command: "unused",
		Env: map[string]string{"API_TOKEN": "${TINGLY_MISSING_WEB_FETCH_BACKEND}"},
	}}}
	r2 := NewRuntime(func() *typ.MCPRuntimeConfig { return customCfg })
	defer r2.Close()
	require.False(t, r2.IsClientToolAvailable("custom", "echo"))
	_, err = r2.CallTool(context.Background(), NormalizeToolName("custom", "echo"), `{}`)
	require.ErrorContains(t, err, "missing environment variable TINGLY_MISSING_WEB_FETCH_BACKEND")
}
