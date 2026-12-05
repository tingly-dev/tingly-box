package protocolserver

import (
	"testing"

	"github.com/stretchr/testify/require"

	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The MCP request path has no feature flag: it runs only when the resolved
// flags select a built-in (Advisor or a web tool). Connected MCP sources never
// switch it on.
func TestServerToolsActiveFollowsBuiltinFlags(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "remote", Transport: "http", Endpoint: "https://example.test/mcp", Enabled: typ.BoolPtr(true)},
	}}
	rt := mcpruntime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	t.Cleanup(rt.Close)
	ph := NewHandler(ProtocolHandlerDeps{MCPRuntime: rt})

	require.False(t, ph.serverToolsActive(typ.RuleFlags{}), "a connected MCP offers nothing to inject")
	require.True(t, ph.serverToolsActive(typ.RuleFlags{WebTool: "mcp_web_search"}), "a rule selecting a web tool opts in")
	require.False(t, ph.serverToolsActive(typ.RuleFlags{WebTool: typ.WebToolNone}), "web_tool=none selects nothing")
	require.True(t, ph.serverToolsActive(typ.RuleFlags{AdvisorService: &typ.AdvisorService{Provider: "p", Model: "m"}}), "a rule selecting the Advisor opts in")
	require.False(t, ph.serverToolsActive(typ.RuleFlags{AdvisorService: &typ.AdvisorService{}}), "an empty advisor flag selects nothing")
	require.False(t, NewHandler(ProtocolHandlerDeps{}).serverToolsActive(typ.RuleFlags{WebTool: "mcp_web_search"}), "no runtime, no MCP path")
}
