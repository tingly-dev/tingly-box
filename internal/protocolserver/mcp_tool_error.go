package protocolserver

import (
	"context"

	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertool"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// newServerExecutor creates a DefaultExecutor backed by this ProtocolHandler.
func (ph *ProtocolHandler) newServerExecutor() *servertool.DefaultExecutor {
	var pipeline *servertool.Pipeline
	if ph.deps.GetServertoolPipeline != nil {
		pipeline = ph.deps.GetServertoolPipeline()
	}
	if pipeline != nil {
		return pipeline.NewExecutor(ph.deps.MCPRuntime)
	}
	return servertool.NewDefaultExecutor(ph.deps.MCPRuntime)
}

// CallMCPToolWithHooks executes response-phase MCP servertool hooks before the
// runtime call. Returns the updated context, result, and error.
func (ph *ProtocolHandler) CallMCPToolWithHooks(ctx context.Context, toolName, arguments string, messages []map[string]any) (context.Context, coretool.ToolResult, error) {
	return ph.newServerExecutor().Execute(ctx, servertool.ToolCall{
		NormalizedName: toolName,
		Arguments:      arguments,
		Messages:       messages,
	})
}
