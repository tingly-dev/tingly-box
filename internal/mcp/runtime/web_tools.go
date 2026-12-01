package runtime

import (
	"maps"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools"
)

// Web tools are the two sources the runtime can serve through the builtin web
// backends. Selection, readiness and execution live in internal/webtools; this
// file is only the runtime adapter (env expansion + source-ID check).

// isWebtoolSource reports whether id names one of the builtin web-tool sources.
func isWebtoolSource(id string) bool {
	return id == mcptools.BuiltinWebtoolsSourceID || id == mcptools.ServerWebtoolsSourceID
}

// webBackend resolves which backend serves a web tool from the source's
// environment. Selection is delegated to webtools so discovery, readiness and
// the stdio executor all agree.
func (r *Runtime) webBackend(source typ.MCPSourceConfig, tool string) (string, error) {
	env := maps.Clone(source.Env)
	expandSourceEnvInPlace(env)
	return webtools.BackendName(env, tool)
}
