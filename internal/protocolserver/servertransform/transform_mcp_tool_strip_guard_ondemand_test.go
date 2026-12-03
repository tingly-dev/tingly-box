package servertransform

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestMCPStripGuard_KeepsOnDemandWebTool is the regression test for the
// injection↔guard inconsistency: the guard authorizes against the *global*
// enabled set, which excludes a request's web_tool opt-in. With MCP on and
// strip-enabled, a rule/scenario-authorized web tool injected just before the
// guard must survive, not be mistaken for a disabled MCP tool and stripped.
func TestMCPStripGuard_KeepsOnDemandWebTool(t *testing.T) {
	// Server Tools source disabled: the on-demand web tool is NOT in the global
	// enabled set, so only the request-scoped fold-in can keep it.
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(false)},
		{ID: mcptools.ServerWebtoolsSourceID, Transport: "stdio", Command: "unused", Enabled: typ.BoolPtr(false), Tools: []string{mcptools.BuiltinWebFetchToolName}},
	}}
	rt := runtime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer rt.Close()

	wire := runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName)
	newReq := func() *openai.ChatCompletionNewParams {
		req := &openai.ChatCompletionNewParams{
			Tools: []openai.ChatCompletionToolUnionParam{
				openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: wire}),
				openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "normal_tool"}),
			},
		}
		require.NoError(t, json.Unmarshal([]byte(`[
			{"role":"assistant","tool_calls":[
				{"id":"call_mcp","type":"function","function":{"name":"`+wire+`","arguments":"{}"}}
			]},
			{"role":"tool","tool_call_id":"call_mcp","content":"fresh_web_fetch_result"}
		]`), &req.Messages))
		return req
	}

	t.Run("on-demand selection survives the guard", func(t *testing.T) {
		req := newReq()
		ctx := protocoltransform.NewTransformContext(req)
		ctx.RuleFlags = typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName}

		require.NoError(t, NewMCPToolStripGuardTransform(rt, true).Apply(ctx))

		require.Len(t, req.Tools, 2, "the freshly injected on-demand web tool must not be stripped")
		msg, err := json.Marshal(req.Messages)
		require.NoError(t, err)
		require.Contains(t, string(msg), "fresh_web_fetch_result", "the live tool result must survive")
		require.NotContains(t, string(msg), "calling disabled tools")
	})

	t.Run("without the selection the guard still strips it", func(t *testing.T) {
		req := newReq()
		ctx := protocoltransform.NewTransformContext(req)
		// No web_tool selection: the disabled source's tool is genuinely disabled.
		require.NoError(t, NewMCPToolStripGuardTransform(rt, true).Apply(ctx))

		require.Len(t, req.Tools, 1, "a disabled MCP tool with no on-demand selection is stripped")
		require.Equal(t, "normal_tool", req.Tools[0].GetFunction().Name)
		msg, err := json.Marshal(req.Messages)
		require.NoError(t, err)
		require.NotContains(t, string(msg), "fresh_web_fetch_result")
		require.Contains(t, string(msg), "calling disabled tools")
	})
}
