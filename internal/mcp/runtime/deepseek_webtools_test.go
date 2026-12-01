package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestDeepSeekWebtoolsReadinessExecutionAndPolicies(t *testing.T) {
	t.Setenv("SERPER_API_KEY", "")
	var auths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		auths = append(auths, req.Header.Get("Authorization"))
		if req.URL.Path == "/v1/tools/fetch" {
			fmt.Fprint(w, `{"title":"Page","content":"page markdown"}`)
			return
		}
		fmt.Fprint(w, `{"results":[{"title":"Result","url":"https://example.com","summary":"model text"}]}`)
	}))
	defer upstream.Close()
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{
			ID: mcptools.ServerWebtoolsSourceID, Command: "must-not-be-spawned", Transport: "stdio",
			Enabled: typ.BoolPtr(true), Tools: mcptools.DefaultBuiltinWebtoolNames(),
			Env: map[string]string{
				"DEEPSEEK_API_KEY": "direct-key", "DEEPSEEK_BASE_URL": upstream.URL,
				"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek",
			},
		},
	}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()
	// The direct token makes DeepSeek ready without any configured provider.
	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName))
	require.Len(t, r.ListBuiltinServerToolsForInjection(context.Background()), 2)
	status, err := r.DiscoverSource(context.Background(), mcptools.ServerWebtoolsSourceID)
	require.NoError(t, err)
	require.Len(t, status.Tools, 2)
	for _, tool := range status.Tools {
		require.Equal(t, "deepseek", tool.Backend)
		require.NotNil(t, tool.Ready)
		require.True(t, *tool.Ready)
	}
	out, err := r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, err)
	require.False(t, out.IsError)
	require.Contains(t, out.FirstText(), "model text")
	out, err = r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://example.com"}`)
	require.NoError(t, err)
	require.Contains(t, out.FirstText(), "page markdown")
	require.Equal(t, []string{"Bearer direct-key", "Bearer direct-key"}, auths, "Search and Fetch share the one direct token")
	cfg.Sources[0].ToolPolicies = map[string]typ.MCPToolPolicy{mcptools.BuiltinWebSearchToolName: {Enabled: typ.BoolPtr(false)}}
	_, err = r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.Error(t, err)
	require.Len(t, auths, 2)
}

func TestDeepSeekWebtoolsTokenRotationAndMissingToken(t *testing.T) {
	var auths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		auths = append(auths, req.Header.Get("Authorization"))
		fmt.Fprint(w, `{"results":[{"summary":"result"}],"content":"page"}`)
	}))
	defer upstream.Close()
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.ServerWebtoolsSourceID, Command: "unused", Enabled: typ.BoolPtr(true),
		Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env: map[string]string{
			"DEEPSEEK_API_KEY": "first-key", "DEEPSEEK_BASE_URL": upstream.URL,
			"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek",
		},
	}}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()
	_, err := r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, err)
	cfg.Sources[0].Env["DEEPSEEK_API_KEY"] = "rotated-key"
	_, err = r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://go.dev"}`)
	require.NoError(t, err)
	require.Equal(t, []string{"Bearer first-key", "Bearer rotated-key"}, auths)
	// An empty token on the default backend is not a readiness gate (DeepSeek
	// stays injectable), but the call must fail with an actionable message
	// instead of sending an empty key.
	delete(cfg.Sources[0].Env, "DEEPSEEK_API_KEY")
	delete(cfg.Sources[0].Env, "WEB_SEARCH_BACKEND")
	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName))
	out, callErr := r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, callErr)
	require.True(t, out.IsError)
	require.Contains(t, out.FirstText(), "DeepSeek token")
	require.Len(t, auths, 2, "a missing token must not reach the upstream")
}

func TestDeepSeekToolAvailabilityUsesSamePolicy(t *testing.T) {
	for _, tools := range [][]string{nil, {"*"}, {" mcp_web_search "}, {"mcp_web_fetch"}} {
		for _, sourceID := range []string{mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebtoolsSourceID} {
			cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
				ID: sourceID, Enabled: typ.BoolPtr(true), Command: "unused", Tools: tools,
				Env: map[string]string{"WEB_SEARCH_BACKEND": "deepseek", "DEEPSEEK_API_KEY": "key"},
			}}}
			r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
			enabled, _ := EffectiveToolPolicy(cfg.Sources[0], "mcp_web_search")
			require.Equal(t, enabled, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			if sourceID == mcptools.ServerWebtoolsSourceID {
				require.Equal(t, enabled, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			}
			cfg.Sources[0].Enabled = typ.BoolPtr(false)
			require.False(t, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			require.False(t, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			cfg.Sources[0].Enabled = typ.BoolPtr(true)
			cfg.Sources[0].ToolPolicies = map[string]typ.MCPToolPolicy{"mcp_web_search": {Enabled: typ.BoolPtr(false)}}
			require.False(t, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			require.False(t, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			r.Close()
		}
	}
}
