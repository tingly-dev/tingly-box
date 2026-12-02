package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// buildBuiltinWebtools compiles the real builtin web-tool stdio server under
// testdata/builtinwebtools so execution crosses an actual subprocess, exactly
// like the Serper/Jina production path (testdata/fakemcp uses the same pattern).
func buildBuiltinWebtools(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	require.NoError(t, err)
	pkgDir := filepath.Join(wd, "testdata", "builtinwebtools")
	if _, err := os.Stat(pkgDir); err != nil {
		t.Fatalf("builtinwebtools source not found at %s: %v", pkgDir, err)
	}

	bin := filepath.Join(t.TempDir(), "builtinwebtools")
	cmd := exec.Command("go", "build", "-o", bin, "./testdata/builtinwebtools")
	cmd.Dir = wd
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build builtinwebtools: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("pkill", "-9", "-f", bin).Run() })
	return bin
}

// deepseekWebtoolsConfig builds a server-webtools source that runs the real
// builtin subprocess with a direct DeepSeek token pointed at a loopback fixture.
func deepseekWebtoolsConfig(bin, baseURL, token string) *typ.MCPRuntimeConfig {
	return &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.ServerWebtoolsSourceID, Command: bin, Transport: "stdio",
		Enabled: typ.BoolPtr(true), Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env: map[string]string{
			"DEEPSEEK_API_KEY": token, "DEEPSEEK_BASE_URL": baseURL,
			"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek",
		},
	}}}
}

func deepseekFixture(t *testing.T, auths *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		*auths = append(*auths, req.Header.Get("Authorization"))
		if req.URL.Path == "/v1/tools/fetch" {
			fmt.Fprint(w, `{"title":"Page","content":"page markdown"}`)
			return
		}
		fmt.Fprint(w, `{"results":[{"title":"Result","url":"https://example.com","summary":"model text"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestWebtoolsExecuteThroughBuiltinSubprocess proves web-tool calls are uniform:
// they run in the mcp-builtin stdio subprocess (not in-process), share the one
// direct token, and run only for a request whose rule selects them.
func TestWebtoolsExecuteThroughBuiltinSubprocess(t *testing.T) {
	t.Setenv("SERPER_API_KEY", "")
	bin := buildBuiltinWebtools(t)
	var auths []string
	upstream := deepseekFixture(t, &auths)
	cfg := deepseekWebtoolsConfig(bin, upstream.URL, "direct-key")
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()

	// Readiness/discovery are static and must not depend on the subprocess.
	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName))
	require.Empty(t, r.ListBuiltinServerToolsForInjection(context.Background()), "no global switch: a rule must select them")
	require.Len(t, r.ListServerToolsForInjectionForFlags(context.Background(), bothWebTools), 2)
	ctx := typ.WithRuleFlags(context.Background(), bothWebTools)
	status, err := r.DiscoverSource(context.Background(), mcptools.ServerWebtoolsSourceID)
	require.NoError(t, err)
	require.Len(t, status.Tools, 2)
	for _, tool := range status.Tools {
		require.Equal(t, "deepseek", tool.Backend)
		require.NotNil(t, tool.Ready)
		require.True(t, *tool.Ready)
	}

	// Execution crosses the real subprocess and the real DeepSeek client.
	out, err := r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, err)
	require.False(t, out.IsError)
	require.Contains(t, out.FirstText(), "model text")
	out, err = r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://example.com"}`)
	require.NoError(t, err)
	require.Contains(t, out.FirstText(), "page markdown")
	require.Equal(t, []string{"Bearer direct-key", "Bearer direct-key"}, auths, "Search and Fetch share the one direct token")

	// A request whose rule does not select the tool errors before any subprocess call.
	_, err = r.CallTool(context.Background(), NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.Error(t, err)
	require.Len(t, auths, 2)
}

// TestWebtoolsTokenRotationThroughReconcile proves token rotation now relies on
// the production save path: configChanged -> Reconcile -> connectionKey change
// (Env) -> subprocess reconnect with the new token. A missing token is not a
// readiness gate but fails on use without touching the upstream.
func TestWebtoolsTokenRotationThroughReconcile(t *testing.T) {
	bin := buildBuiltinWebtools(t)
	var auths []string
	upstream := deepseekFixture(t, &auths)
	cfg := deepseekWebtoolsConfig(bin, upstream.URL, "first-key")
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()
	ctx := typ.WithRuleFlags(context.Background(), bothWebTools)

	_, err := r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, err)

	// Rotate the token and reconcile the way a settings save does.
	cfg.Sources[0].Env["DEEPSEEK_API_KEY"] = "rotated-key"
	r.Reconcile(context.Background())
	_, err = r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), `{"url":"https://go.dev"}`)
	require.NoError(t, err)
	require.Equal(t, []string{"Bearer first-key", "Bearer rotated-key"}, auths, "reconcile must reconnect the subprocess with the rotated token")

	// An empty token on the default backend is not a readiness gate (DeepSeek
	// stays injectable), but the call must fail with an actionable message
	// instead of sending an empty key.
	delete(cfg.Sources[0].Env, "DEEPSEEK_API_KEY")
	delete(cfg.Sources[0].Env, "WEB_SEARCH_BACKEND")
	r.Reconcile(context.Background())
	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName))
	out, callErr := r.CallTool(ctx, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
	require.NoError(t, callErr)
	require.True(t, out.IsError)
	require.Contains(t, out.FirstText(), "token")
	require.Len(t, auths, 2, "a missing token must not reach the upstream")
}

// TestExplicitDeepSeekNoTokenStaysInjectable locks the fix for the case the
// settings UI produces: it persists an explicit WEB_*_BACKEND=deepseek on save,
// even before a token is entered. That must NOT gate injection — a missing
// DeepSeek token stays available and fails with an actionable error on use.
func TestExplicitDeepSeekNoTokenStaysInjectable(t *testing.T) {
	t.Setenv("SERPER_API_KEY", "")
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.ServerWebtoolsSourceID, Command: "unused", Enabled: typ.BoolPtr(true),
		Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env:   map[string]string{"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek"},
	}}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()
	for _, toolName := range mcptools.DefaultBuiltinWebtoolNames() {
		require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, toolName),
			"explicit deepseek without a token must stay injectable (%s)", toolName)
	}
}

// The MCP web tools follow source/tool policy; the Server web tools have no
// switch, so their availability is configuration only.
func TestDeepSeekToolAvailabilityUsesSamePolicy(t *testing.T) {
	for _, tools := range [][]string{nil, {"*"}, {" mcp_web_search "}, {"mcp_web_fetch"}} {
		for _, sourceID := range []string{mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebtoolsSourceID} {
			cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
				ID: sourceID, Enabled: typ.BoolPtr(true), Command: "unused", Tools: tools,
				Env: map[string]string{"WEB_SEARCH_BACKEND": "deepseek", "DEEPSEEK_API_KEY": "key"},
			}}}
			r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
			server := sourceID == mcptools.ServerWebtoolsSourceID
			enabled, _ := EffectiveToolPolicy(cfg.Sources[0], "mcp_web_search")
			require.Equal(t, enabled, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			require.Equal(t, server, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			cfg.Sources[0].Enabled = typ.BoolPtr(false)
			require.False(t, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			require.Equal(t, server, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			cfg.Sources[0].Enabled = typ.BoolPtr(true)
			cfg.Sources[0].ToolPolicies = map[string]typ.MCPToolPolicy{"mcp_web_search": {Enabled: typ.BoolPtr(false)}}
			require.False(t, r.IsClientToolAvailable(sourceID, "mcp_web_search"))
			require.Equal(t, server, r.IsBuiltinServerToolAvailable(sourceID, "mcp_web_search"))
			r.Close()
		}
	}
}

// A DeepSeek backend without a token stays injectable (not gated), but the
// catalog's display readiness says it is not ready, so the UI can ask for it.
func TestWebtoolsCatalogReadyReportsMissingToken(t *testing.T) {
	cfg := deepseekWebtoolsConfig("unused-builtin", "http://127.0.0.1:1", "")
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()

	require.True(t, r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName))
	status, err := r.DiscoverSource(context.Background(), mcptools.ServerWebtoolsSourceID)
	require.NoError(t, err)
	require.Len(t, status.Tools, 2)
	for _, tool := range status.Tools {
		require.NotNil(t, tool.Ready)
		require.False(t, *tool.Ready, tool.Name)
	}
}

var bothWebTools = typ.RuleFlags{WebTool: mcptools.BuiltinWebSearchToolName + "," + mcptools.BuiltinWebFetchToolName}

// Web tools follow the rule's web_tool flag only: a rule that selects nothing
// or "none" gets none, even with the source and tool policies on.
func TestWebtoolsFollowTheRuleFlagOnly(t *testing.T) {
	cfg := deepseekWebtoolsConfig("unused-builtin", "http://127.0.0.1:1", "direct-key")
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()

	require.False(t, r.HasBuiltinServerTools())
	require.Empty(t, r.ListServerToolsForInjectionForFlags(context.Background(), typ.RuleFlags{}))
	require.Len(t, r.ListServerToolsForInjectionForFlags(context.Background(), bothWebTools), 2)
	fetch := typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName}
	injected := r.ListServerToolsForInjectionForFlags(context.Background(), fetch)
	require.Len(t, injected, 1)
	require.Equal(t, NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), injected[0].GetFunction().Name)
	none := typ.RuleFlags{WebTool: typ.WebToolNone}
	require.Empty(t, r.ListServerToolsForInjectionForFlags(context.Background(), none))
	for _, flags := range []typ.RuleFlags{{}, none, fetch} {
		_, err := r.CallTool(typ.WithRuleFlags(context.Background(), flags),
			NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), `{"query":"go"}`)
		require.ErrorContains(t, err, "disabled or not configured", flags.WebTool)
	}
}
