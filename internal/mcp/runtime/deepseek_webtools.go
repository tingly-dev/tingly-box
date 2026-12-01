package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
)

func isWebtoolSource(id string) bool {
	return id == mcptools.BuiltinWebtoolsSourceID || id == mcptools.ServerWebtoolsSourceID
}

// deepseekService builds the web-tool client from the connection's directly
// entered DEEPSEEK_API_KEY. Search and Fetch share the one token because they
// are the same DeepSeek account. An empty token yields an unavailable service
// whose calls fail with an actionable "enter a token" error; DeepSeek stays the
// default backend either way. DEEPSEEK_BASE_URL optionally overrides the base.
func deepseekService(env map[string]string) *deepseek.Service {
	return deepseek.Direct(env["DEEPSEEK_API_KEY"], env["DEEPSEEK_BASE_URL"])
}

func (r *Runtime) webBackend(source typ.MCPSourceConfig, tool string) (string, error) {
	env := maps.Clone(source.Env)
	expandSourceEnvInPlace(env)
	return mcptools.WebBackend(env, tool, deepseekService(env).Available())
}

func (r *Runtime) callDeepSeekWebtool(ctx context.Context, sourceID, toolName, arguments string) (coretool.ToolResult, bool, error) {
	if !isWebtoolSource(sourceID) || (toolName != mcptools.BuiltinWebSearchToolName && toolName != mcptools.BuiltinWebFetchToolName) {
		return coretool.ToolResult{}, false, nil
	}
	cfg := r.GetConfig()
	if cfg == nil {
		return coretool.ToolResult{}, false, nil
	}
	for _, source := range cfg.Sources {
		if source.ID != sourceID {
			continue
		}
		// Keep source/tool opt-in and allow lists authoritative on both surfaces.
		// Server web tools additionally honor the governing rule's web_tool
		// opt-in (on-demand), so a rule-selected tool executes without the
		// global Server Tools switch.
		authorized := false
		if sourceID == mcptools.ServerWebtoolsSourceID {
			authorized = r.serverWebtoolAvailable(ctx, sourceID, toolName)
		} else {
			authorized = r.IsClientToolAvailable(sourceID, toolName)
		}
		if !authorized {
			return coretool.ToolResult{}, true, fmt.Errorf("web tool is disabled or not configured")
		}
		backend, err := r.webBackend(source, toolName)
		if err != nil {
			return coretool.ErrorToolResult(err.Error()), true, nil
		}
		if backend != "deepseek" {
			return coretool.ToolResult{}, false, nil
		}
		r.sourcesMu.RLock()
		closed := r.closed
		r.sourcesMu.RUnlock()
		if closed {
			return coretool.ToolResult{}, true, fmt.Errorf("MCP runtime is shutting down")
		}
		var args map[string]any
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return coretool.ErrorToolResult("invalid arguments JSON: " + err.Error()), true, nil
		}
		operation := "search"
		if toolName == mcptools.BuiltinWebFetchToolName {
			operation = "fetch"
		}
		env := maps.Clone(source.Env)
		expandSourceEnvInPlace(env)
		text, err := deepseekService(env).Tool(ctx, operation, args)
		if err != nil {
			return coretool.ErrorToolResult(err.Error()), true, nil
		}
		return coretool.TextToolResult(text), true, nil
	}
	return coretool.ToolResult{}, false, nil
}

// DeepSeekServerService resolves the same enabled source and direct token used by
// gateway-injected tools. Direct endpoints must not bypass these choices.
func (r *Runtime) DeepSeekServerService(toolName string) (*deepseek.Service, error) {
	if r == nil || !r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, toolName) {
		return nil, fmt.Errorf("Server Tool is disabled or not configured")
	}
	cfg := r.GetConfig()
	if cfg != nil {
		for _, source := range cfg.Sources {
			if source.ID != mcptools.ServerWebtoolsSourceID {
				continue
			}
			backend, err := r.webBackend(source, toolName)
			if err != nil || backend != "deepseek" {
				break
			}
			env := maps.Clone(source.Env)
			expandSourceEnvInPlace(env)
			service := deepseekService(env)
			if service.Available() {
				return service, nil
			}
		}
	}
	return nil, fmt.Errorf("enter a DeepSeek token for this Server Tool in the web tool settings")
}
