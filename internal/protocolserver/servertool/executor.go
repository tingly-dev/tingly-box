package servertool

import (
	"context"
	"encoding/json"
	"fmt"

	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// ToolCall describes a single MCP tool invocation.
type ToolCall struct {
	NormalizedName string
	Arguments      string
	Messages       []map[string]any
}

// RuntimeCaller is the subset of the tool runtime used by DefaultExecutor.
type RuntimeCaller interface {
	CallTool(ctx context.Context, normalizedName, arguments string) (coretool.ToolResult, error)
	ListCallableServerToolNames(ctx context.Context) map[string]struct{}
}

// Executor executes a single MCP tool call through the full pipeline:
// name validation, callable guard, hooks, and dispatch.
type Executor interface {
	Execute(ctx context.Context, call ToolCall) (context.Context, coretool.ToolResult, error)
}

// DefaultExecutor is the standard implementation of Executor.
type DefaultExecutor struct {
	runtime RuntimeCaller
	hooks   []Hook
}

// NewDefaultExecutor creates a DefaultExecutor with no hooks.
// Use Pipeline.NewExecutor to get an executor with registered tool hooks.
func NewDefaultExecutor(rt RuntimeCaller) *DefaultExecutor {
	return &DefaultExecutor{runtime: rt}
}

// Execute runs the full tool-call pipeline and returns the updated context, result, and error.
func (e *DefaultExecutor) Execute(ctx context.Context, call ToolCall) (context.Context, coretool.ToolResult, error) {
	toolName := call.NormalizedName

	// 1. Validate that the name looks like an MCP tool name.
	if !IsMCPToolName(toolName) {
		return ctx,
			disabledToolErrorPayload(toolName),
			fmt.Errorf("non-MCP tool routed to MCP executor: %s", toolName)
	}

	// 2. Guard: reject disabled / uncallable tools.
	if !e.isCallable(ctx, toolName) {
		return ctx,
			disabledToolErrorPayload(toolName),
			fmt.Errorf("calling disabled tools: %s", toolName)
	}

	// 3. Apply pre-call hooks.
	ctx = applyHooks(ctx, toolName, call.Messages, e.hooks)

	// 4. Dispatch to the runtime.
	result, err := e.runtime.CallTool(ctx, toolName, call.Arguments)
	if err != nil {
		result = normalizeError(err)
	}

	return ctx, result, err
}

func (e *DefaultExecutor) isCallable(ctx context.Context, toolName string) bool {
	if e.runtime == nil {
		return false
	}
	callable := e.runtime.ListCallableServerToolNames(ctx)
	_, ok := callable[toolName]
	return ok
}

func disabledToolErrorPayload(toolName string) coretool.ToolResult {
	payload, _ := json.Marshal(map[string]string{"error": "calling disabled tools: " + toolName})
	return coretool.ErrorToolResult(string(payload))
}

func normalizeError(err error) coretool.ToolResult {
	if err == nil {
		return coretool.ToolResult{}
	}
	payload, _ := json.Marshal(map[string]string{"error": err.Error()})
	return coretool.ErrorToolResult(string(payload))
}
