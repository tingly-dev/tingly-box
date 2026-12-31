package servertransform

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/shared"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestNativeWebToolsAreStrippedOnlyAfterServerReplacementInjection(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "webtools", Transport: "stdio", Command: "unused", Enabled: typ.BoolPtr(true), Tools: []string{"mcp_web_fetch"}},
		{ID: "server-webtools", Transport: "stdio", Command: "unused", Enabled: typ.BoolPtr(true), Tools: []string{"mcp_web_search", "mcp_web_fetch"}},
	}}
	t.Setenv("SERPER_API_KEY", "")
	rt := runtime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer rt.Close()
	native := func() *openai.ChatCompletionNewParams {
		return &openai.ChatCompletionNewParams{Tools: []openai.ChatCompletionToolUnionParam{
			openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_search"}),
			openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_fetch"}),
		}}
	}
	strip := NewNativeWebSearchStripTransform(rt)
	ctx := protocoltransform.NewTransformContext(native())
	// Web tools are offered only to a request whose rule selects them.
	ctx.RuleFlags = bothWebTools
	require.NoError(t, strip.Apply(ctx))
	require.Len(t, ctx.Request.(*openai.ChatCompletionNewParams).Tools, 2, "availability alone is not injection")
	inject := NewMCPToolInjectionTransform(rt)
	require.NoError(t, inject.Apply(ctx))
	require.NoError(t, strip.Apply(ctx))
	// Since #2860 an unset backend resolves to DeepSeek, which is injectable
	// without a credential, so both server replacements are injected and both
	// native tools are stripped — the remaining set is no longer fetch-only.
	require.Equal(t, []string{
		"tingly_box_mcp__server-webtools__mcp_web_fetch",
		"tingly_box_mcp__server-webtools__mcp_web_search",
	}, extractOpenAIToolNames(ctx.Request.(*openai.ChatCompletionNewParams).Tools))
	selected := native()
	selected.ToolChoice.OfFunctionToolChoice = &openai.ChatCompletionNamedToolChoiceParam{Function: openai.ChatCompletionNamedToolChoiceFunctionParam{Name: "web_fetch"}}
	selectedCtx := protocoltransform.NewTransformContext(selected)
	selectedCtx.RuleFlags = bothWebTools
	require.NoError(t, inject.Apply(selectedCtx))
	require.NoError(t, strip.Apply(selectedCtx))
	require.Contains(t, extractOpenAIToolNames(selected.Tools), "web_fetch", "explicit native choice must remain valid")
}

var bothWebTools = typ.RuleFlags{WebTool: "mcp_web_search,mcp_web_fetch"}

func TestIsNativeWebToolName_Search(t *testing.T) {
	cases := []struct {
		name   string
		expect bool
	}{
		{"web_search", true},
		{"WebSearch", true},
		{"websearch", true},
		{"WEB_SEARCH", true},
		{"web_fetch", false},
		{"mcp_web_search", false},
		{"mcp__tb__tingly_box_mcp__webtools__mcp_web_search", false},
	}
	for _, tc := range cases {
		got := isNativeWebToolName(tc.name, true, false)
		if got != tc.expect {
			t.Errorf("isNativeWebToolName(%q, stripSearch=true): got %v, want %v", tc.name, got, tc.expect)
		}
	}
}

func TestIsNativeWebToolName_Fetch(t *testing.T) {
	cases := []struct {
		name   string
		expect bool
	}{
		{"web_fetch", true},
		{"WebFetch", true},
		{"webfetch", true},
		{"web_search", false},
		{"WebSearch", false},
	}
	for _, tc := range cases {
		got := isNativeWebToolName(tc.name, false, true)
		if got != tc.expect {
			t.Errorf("isNativeWebToolName(%q, stripFetch=true): got %v, want %v", tc.name, got, tc.expect)
		}
	}
}

func TestDeepSeekReplacementKeepsNativeStrippingSemantics(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{ID: "server-webtools", Env: map[string]string{"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek", "DEEPSEEK_API_KEY": "configured"}, Command: "unused", Enabled: typ.BoolPtr(true), Tools: []string{"mcp_web_search", "mcp_web_fetch"}}}}
	rt := runtime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer rt.Close()
	req := &openai.ChatCompletionNewParams{Tools: []openai.ChatCompletionToolUnionParam{
		openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_search"}),
		openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_fetch"}),
	}}
	ctx := protocoltransform.NewTransformContext(req)
	ctx.RuleFlags = bothWebTools
	require.NoError(t, NewMCPToolInjectionTransform(rt).Apply(ctx))
	require.NoError(t, NewNativeWebSearchStripTransform(rt).Apply(ctx))
	require.Equal(t, []string{"tingly_box_mcp__server-webtools__mcp_web_fetch", "tingly_box_mcp__server-webtools__mcp_web_search"}, extractOpenAIToolNames(req.Tools))
}

func newWebtoolsStripRuntime(t *testing.T) *runtime.Runtime {
	t.Helper()
	t.Setenv("SERPER_API_KEY", "")
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "server-webtools", Transport: "stdio", Command: "unused", Enabled: typ.BoolPtr(true), Tools: []string{"mcp_web_search", "mcp_web_fetch"}},
	}}
	rt := runtime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	t.Cleanup(rt.Close)
	return rt
}

func injectedAndStripped[T protocoltransform.RequestUnionConstraint](t *testing.T, rt *runtime.Runtime, req T) *protocoltransform.TransformContext {
	t.Helper()
	ctx := protocoltransform.NewTransformContext(req)
	ctx.RuleFlags = bothWebTools
	require.NoError(t, NewMCPToolInjectionTransform(rt).Apply(ctx))
	require.NoError(t, NewNativeWebSearchStripTransform(rt).Apply(ctx))
	return ctx
}

func allowedToolsChoice(names ...string) openai.ChatCompletionToolChoiceOptionUnionParam {
	tools := make([]map[string]any, 0, len(names))
	for _, name := range names {
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": name}})
	}
	return openai.ToolChoiceOptionAllowedTools(openai.ChatCompletionAllowedToolsParam{
		Mode:  openai.ChatCompletionAllowedToolsModeAuto,
		Tools: tools,
	})
}

func TestAllowedToolsKeepsReferencedNativeWebTools(t *testing.T) {
	rt := newWebtoolsStripRuntime(t)
	newReq := func(choice openai.ChatCompletionToolChoiceOptionUnionParam) *openai.ChatCompletionNewParams {
		req := &openai.ChatCompletionNewParams{Tools: []openai.ChatCompletionToolUnionParam{
			openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_search"}),
			openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "web_fetch"}),
			openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "other"}),
		}}
		req.ToolChoice = choice
		return req
	}

	t.Run("search only", func(t *testing.T) {
		req := newReq(allowedToolsChoice("web_search", "other"))
		injectedAndStripped(t, rt, req)
		names := extractOpenAIToolNames(req.Tools)
		require.Contains(t, names, "web_search", "a native tool referenced by allowed_tools must remain defined")
		require.NotContains(t, names, "web_fetch")
		require.Contains(t, names, "other")
		require.Contains(t, names, "tingly_box_mcp__server-webtools__mcp_web_search")
		require.Contains(t, names, "tingly_box_mcp__server-webtools__mcp_web_fetch")
	})

	t.Run("fetch only", func(t *testing.T) {
		req := newReq(allowedToolsChoice("web_fetch"))
		injectedAndStripped(t, rt, req)
		names := extractOpenAIToolNames(req.Tools)
		require.Contains(t, names, "web_fetch")
		require.NotContains(t, names, "web_search")
	})

	t.Run("unrelated selection", func(t *testing.T) {
		req := newReq(allowedToolsChoice("other"))
		injectedAndStripped(t, rt, req)
		names := extractOpenAIToolNames(req.Tools)
		require.NotContains(t, names, "web_search")
		require.NotContains(t, names, "web_fetch")
		require.Contains(t, names, "tingly_box_mcp__server-webtools__mcp_web_search")
		require.Contains(t, names, "tingly_box_mcp__server-webtools__mcp_web_fetch")
	})

	t.Run("no replacement injected", func(t *testing.T) {
		req := newReq(allowedToolsChoice("web_search"))
		ctx := protocoltransform.NewTransformContext(req)
		require.NoError(t, NewNativeWebSearchStripTransform(rt).Apply(ctx))
		names := extractOpenAIToolNames(req.Tools)
		require.Contains(t, names, "web_search")
		require.Contains(t, names, "web_fetch")
		require.Len(t, names, 3)
	})
}

func TestConstrainedNativeAnthropicWebToolsAreRetained(t *testing.T) {
	rt := newWebtoolsStripRuntime(t)

	t.Run("v1 constraints", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			tool anthropic.ToolUnionParam
			kept string
			cut  string
		}{
			{
				name: "search allowed_domains",
				tool: anthropic.ToolUnionParam{OfWebSearchTool20250305: &anthropic.WebSearchTool20250305Param{AllowedDomains: []string{"example.com"}}},
				kept: "web_search", cut: "web_fetch",
			},
			{
				name: "search blocked_domains",
				tool: anthropic.ToolUnionParam{OfWebSearchTool20260209: &anthropic.WebSearchTool20260209Param{BlockedDomains: []string{"blocked.test"}}},
				kept: "web_search", cut: "web_fetch",
			},
			{
				name: "search max_uses",
				tool: anthropic.ToolUnionParam{OfWebSearchTool20250305: &anthropic.WebSearchTool20250305Param{MaxUses: param.NewOpt[int64](2)}},
				kept: "web_search", cut: "web_fetch",
			},
			{
				name: "fetch max_uses",
				tool: anthropic.ToolUnionParam{OfWebFetchTool20250910: &anthropic.WebFetchTool20250910Param{MaxUses: param.NewOpt[int64](4)}},
				kept: "web_fetch", cut: "web_search",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				unconstrained := anthropic.ToolUnionParam{OfWebFetchTool20250910: &anthropic.WebFetchTool20250910Param{}}
				if tc.kept == "web_fetch" {
					unconstrained = anthropic.ToolUnionParam{OfWebSearchTool20250305: &anthropic.WebSearchTool20250305Param{}}
				}
				req := &anthropic.MessageNewParams{Tools: []anthropic.ToolUnionParam{tc.tool, unconstrained}}
				injectedAndStripped(t, rt, req)
				var searches, fetches int
				for _, tool := range req.Tools {
					if tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil {
						searches++
					}
					if tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil {
						fetches++
					}
				}
				wantSearches, wantFetches := 0, 0
				if tc.kept == "web_search" {
					wantSearches = 1
				} else {
					wantFetches = 1
				}
				require.Equal(t, wantSearches, searches, "constrained native definition must be retained, unconstrained one stripped")
				require.Equal(t, wantFetches, fetches)
			})
		}
	})

	t.Run("beta constraints", func(t *testing.T) {
		req := &anthropic.BetaMessageNewParams{Tools: []anthropic.BetaToolUnionParam{
			{OfWebSearchTool20250305: &anthropic.BetaWebSearchTool20250305Param{AllowedDomains: []string{"example.com"}}},
			{OfWebFetchTool20260309: &anthropic.BetaWebFetchTool20260309Param{MaxUses: param.NewOpt[int64](1)}},
		}}
		injectedAndStripped(t, rt, req)
		var searches, fetches int
		for _, tool := range req.Tools {
			if tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil {
				searches++
			}
			if tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil {
				fetches++
			}
		}
		require.Equal(t, 1, searches)
		require.Equal(t, 1, fetches)
	})
}
