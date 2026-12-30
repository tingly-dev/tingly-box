package tools

// The Advisor source lets an agent consult a second model for a review
// (.design/advisor-mcp.md). It is an ordinary built-in MCP source that runs in
// process, like Images; the tool lives in internal/mcp/advisortools.

const (
	BuiltinAdvisorSourceID   = "advisor"
	BuiltinAdvisorSourceName = "Built-in Advisor"
	BuiltinAdvisorToolName   = "advisor"
)
