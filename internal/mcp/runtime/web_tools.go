package runtime

import (
	"maps"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
)

// Web tools are the two sources the runtime can execute in-process (DeepSeek
// direct HTTP) instead of forwarding to a spawned MCP server. Everything that
// is not DeepSeek-specific lives here; the DeepSeek in-process execution hook is
// in deepseek_webtools.go.

// isWebtoolSource reports whether id names one of the builtin web-tool sources.
func isWebtoolSource(id string) bool {
	return id == mcptools.BuiltinWebtoolsSourceID || id == mcptools.ServerWebtoolsSourceID
}

// webBackend resolves which backend serves a web tool from the source's
// environment. DeepSeek availability is derived here (not stored) so a rotated
// or cleared token takes effect immediately; Serper/Jina stay explicit choices.
func (r *Runtime) webBackend(source typ.MCPSourceConfig, tool string) (string, error) {
	env := maps.Clone(source.Env)
	expandSourceEnvInPlace(env)
	return mcptools.WebBackend(env, tool, deepseek.FromEnv(env).Available())
}
