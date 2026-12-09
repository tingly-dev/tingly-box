package runtime

import (
	"maps"
	"strings"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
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
	return webtools.BackendName(ExpandedSourceEnv(source), tool)
}

// ExpandedSourceEnv returns a copy of the source env with ${VAR} references
// resolved, the env the web-tool backends actually see.
func ExpandedSourceEnv(source typ.MCPSourceConfig) map[string]string {
	env := maps.Clone(source.Env)
	if env == nil {
		env = map[string]string{}
	}
	expandSourceEnvInPlace(env)
	return env
}

// SetWebToolGlobalProxy gives the runtime the System global proxy URL. A
// web-tool source whose proxy mode is "global" gets it at launch as
// WEB_GLOBAL_PROXY_URL; it is never stored on the source.
func (r *Runtime) SetWebToolGlobalProxy(get func() string) {
	if r != nil {
		r.webGlobalProxy = get
	}
}

// injectWebGlobalProxy sets WEB_GLOBAL_PROXY_URL in env (a launch-time copy)
// when env follows the global proxy. Other modes are left alone so a change of
// the global proxy does not restart processes that do not use it.
func (r *Runtime) injectWebGlobalProxy(env map[string]string) {
	if env == nil || webproxy.Mode(env) != webproxy.ModeGlobal {
		return
	}
	delete(env, webproxy.EnvGlobalURL)
	if r.webGlobalProxy != nil {
		if global := strings.TrimSpace(r.webGlobalProxy()); global != "" {
			env[webproxy.EnvGlobalURL] = global
		}
	}
}

// WebToolEnv is the env a web-tool source's backends see: ${VAR} references
// resolved and the global proxy injected when the source follows it.
func (r *Runtime) WebToolEnv(source typ.MCPSourceConfig) map[string]string {
	env := ExpandedSourceEnv(source)
	r.injectWebGlobalProxy(env)
	return env
}
