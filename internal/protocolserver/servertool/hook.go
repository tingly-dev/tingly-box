package servertool

import (
	"context"

	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Hook prepares runtime context for a specific MCP servertool call.
// Hooks run after the worker response arrives and before local tool execution.
type Hook interface {
	Match(toolName string) bool
	PrepareContext(ctx context.Context, messages []map[string]any) context.Context
}

// applyHooks runs all matching hooks for the given tool name and returns the updated context.
func applyHooks(ctx context.Context, toolName string, messages []map[string]any, hooks []Hook) context.Context {
	for _, hook := range hooks {
		if hook.Match(toolName) {
			ctx = hook.PrepareContext(ctx, messages)
		}
	}
	return ctx
}

// ScenarioFromContext reads the scenario stored under client.ScenarioContextKey
// (set by the protocol server's routing middleware).
func ScenarioFromContext(ctx context.Context) (typ.RuleScenario, bool) {
	v := ctx.Value(client.ScenarioContextKey)
	if v == nil {
		return "", false
	}
	return typ.RuleScenario(v.(string)), true
}
