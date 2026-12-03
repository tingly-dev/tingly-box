package constant

// Canonical builtin web-tool names. Shared by internal/webtools (the backends),
// internal/mcp/tools (the MCP source config) and internal/typ (the web_tool
// rule flag). Living in this leaf package keeps a single source of truth while
// letting internal/webtools avoid importing internal/mcp.
const (
	WebSearchToolName = "mcp_web_search"
	WebFetchToolName  = "mcp_web_fetch"
)
