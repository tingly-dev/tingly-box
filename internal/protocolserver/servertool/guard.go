package servertool

import coretool "github.com/tingly-dev/tingly-box/internal/tool"

// IsMCPToolName reports whether name looks like a normalized MCP tool name
// (i.e. it parses successfully via ParseNormalizedToolName).
func IsMCPToolName(name string) bool {
	return coretool.IsMCPToolName(name)
}
