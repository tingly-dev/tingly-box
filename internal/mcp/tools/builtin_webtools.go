package tools

import "github.com/tingly-dev/tingly-box/internal/constant"

// The web-tool backends, selection, readiness and schemas live in
// internal/webtools. This file holds the MCP-source identifiers and re-exports
// the canonical tool names (defined in internal/constant) so existing callers
// keep using mcptools.

const (
	ServerWebtoolsSourceID    = "server-webtools"
	ServerWebtoolsSourceName  = "Server Web Tools"
	BuiltinWebtoolsSourceID   = "webtools"
	BuiltinWebtoolsSourceName = "Built-in Web Tools"

	BuiltinWebSearchToolName = constant.WebSearchToolName
	BuiltinWebFetchToolName  = constant.WebFetchToolName
)

var builtinWebtoolDefaultNames = []string{
	BuiltinWebSearchToolName,
	BuiltinWebFetchToolName,
}

// DefaultBuiltinWebtoolNames returns a copy of default builtin webtools names.
func DefaultBuiltinWebtoolNames() []string {
	out := make([]string, len(builtinWebtoolDefaultNames))
	copy(out, builtinWebtoolDefaultNames)
	return out
}
