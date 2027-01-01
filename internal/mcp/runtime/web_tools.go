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

// toolScopedWebtoolEnv resolves a web-tool source's env for one tool. Search and
// Fetch share the source and its env map, but their backends are independent:
// an unresolved ${VAR} reference for an env key the tool's backend does not
// consume (e.g. SERPER_API_KEY while Fetch uses Jina/DeepSeek) is dropped from
// the tool-scoped copy instead of blocking that tool. References on keys the
// tool does depend on are returned as blocking issues, so the tool stays
// unavailable until they resolve. The returned env is expanded and ready to
// hand to the tool source and webtools.Ready.
func toolScopedWebtoolEnv(source typ.MCPSourceConfig, toolName string) (map[string]string, []EnvRefIssue) {
	env := maps.Clone(source.Env)
	if env == nil {
		env = map[string]string{}
	}
	missing := make(map[string][]string)
	for k, v := range env {
		expanded, vars := expandStringEnvRefs(v, env, true)
		env[k] = expanded
		if len(vars) > 0 {
			missing[k] = vars
		}
	}
	relevant := webtoolRelevantEnvKeys(env, toolName)
	var blocking []EnvRefIssue
	for k, vars := range missing {
		if relevant[k] {
			for _, name := range vars {
				blocking = append(blocking, EnvRefIssue{SourceID: source.ID, FieldPath: "env." + k, VarName: name})
			}
			continue
		}
		delete(env, k)
	}
	return env, blocking
}

// webtoolRelevantEnvKeys reports the env keys toolName's backend reads: the
// tool's backend selector, the required credential of the selected backend, and
// the DeepSeek token/endpoint when DeepSeek is selected. Optional credentials
// (Jina, Firecrawl) are not required for readiness.
func webtoolRelevantEnvKeys(env map[string]string, toolName string) map[string]bool {
	selector := "WEB_SEARCH_BACKEND"
	if toolName == webtools.ToolWebFetch {
		selector = "WEB_FETCH_BACKEND"
	}
	relevant := map[string]bool{selector: true}
	backend, err := webtools.BackendName(env, toolName)
	if err != nil {
		return relevant
	}
	switch backend {
	case webtools.BackendDeepSeek:
		relevant["DEEPSEEK_API_KEY"] = true
		relevant["DEEPSEEK_BASE_URL"] = true
	case webtools.BackendSerper, webtools.BackendKeenable:
		if key := webtools.KeyEnv(backend); key != "" {
			relevant[key] = true
		}
	}
	return relevant
}
