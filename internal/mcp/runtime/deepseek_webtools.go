package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
)

// This file is the DeepSeek in-process execution hook for web tools. The
// backend client, its env contract and model-facing rendering live in
// internal/webtools/deepseek; generic backend selection lives in web_tools.go.
// What stays here is genuinely runtime wiring: the per-request tool-call loop,
// source/tool authorization (server policy or the governing rule's web_tool
// opt-in), direct-token resolution and the shutdown guard. Serper/Jina run
// through the spawned mcp-builtin server; DeepSeek is the only backend that
// executes in-process so it needs this branch.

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
		text, err := deepseek.FromEnv(env).Tool(ctx, operation, args)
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
			service := deepseek.FromEnv(env)
			if service.Available() {
				return service, nil
			}
		}
	}
	return nil, fmt.Errorf("enter a DeepSeek token for this Server Tool in the web tool settings")
}
