package protocolserver

import (
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The MCP request path has no feature flag: it runs only when there is a
// Server Tool to offer (a ready one, or the rule's web_tool selection).
// Connected MCP sources never switch it on.
func TestServerToolsActiveFollowsServerToolsNotAFlag(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "remote", Transport: "http", Endpoint: "https://example.test/mcp", Enabled: typ.BoolPtr(true)},
		{ID: "advisor", Name: "advisor", Transport: "advisor", Enabled: typ.BoolPtr(true),
			Visibility: typ.ToolVisibilityServer, Tools: []string{"advisor"}, Advisor: &typ.AdvisorConfig{}},
	}}
	rt := mcpruntime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	t.Cleanup(rt.Close)
	rt.VirtualRegistry().Register(coretool.VirtualTool{
		Name: "advisor", Description: "advisor", InputSchema: mcp.ToolInputSchema{Type: "object"}, Visibility: typ.ToolVisibilityServer,
	})
	ph := NewHandler(ProtocolHandlerDeps{MCPRuntime: rt})

	require.False(t, ph.serverToolsActive(typ.RuleFlags{}), "a connected MCP and an unready Advisor offer nothing to inject")
	require.True(t, ph.serverToolsActive(typ.RuleFlags{WebTool: "mcp_web_search"}), "a rule selecting a web tool opts in")
	require.False(t, ph.serverToolsActive(typ.RuleFlags{WebTool: typ.WebToolNone}), "web_tool=none selects nothing")

	cfg.Sources[1].Advisor.ProviderUUID = "p"
	require.True(t, ph.serverToolsActive(typ.RuleFlags{}), "a ready Advisor needs no rule")

	cfg.Sources[1].Enabled = typ.BoolPtr(false)
	require.False(t, ph.serverToolsActive(typ.RuleFlags{}), "a switched-off Server Tool is not offered")

	require.False(t, NewHandler(ProtocolHandlerDeps{}).serverToolsActive(typ.RuleFlags{WebTool: "mcp_web_search"}), "no runtime, no MCP path")
}
