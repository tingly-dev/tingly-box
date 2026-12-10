package protocolserver

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestApplyClaudeCodeClientHints_AttachesBetasAndAgentHeaders(t *testing.T) {
	c := newGinContext(t)
	c.Request.Header.Add("anthropic-beta", "claude-code-20250219, oauth-2025-04-20,per-turn-control-2026-07-01")
	c.Request.Header.Add("anthropic-beta", "fast-mode-2026-02-01")
	c.Request.Header.Set("x-claude-code-agent-id", " agent-7 ")
	c.Request.Header.Set("x-claude-code-parent-agent-id", "agent-main")
	c.Request.Header.Set("x-claude-code-request-class", "subagent")
	c.Request.Header.Set("x-claude-code-agent-type", "explore")
	c.Request.Header.Set("x-app", "cli-bg")

	applyClaudeCodeClientHints(c)

	got := typ.GetClaudeCodeClientHints(c.Request.Context())
	assert.Equal(t, []string{"claude-code-20250219", "oauth-2025-04-20", "per-turn-control-2026-07-01", "fast-mode-2026-02-01"}, got.Betas)
	assert.Equal(t, "agent-7", got.AgentID)
	assert.Equal(t, "agent-main", got.ParentAgentID)
	assert.Equal(t, "subagent", got.RequestClass)
	assert.Equal(t, "explore", got.AgentType)
	assert.True(t, got.BackgroundSession)
}

func TestApplyClaudeCodeClientHints_InteractiveXAppIsNotAHint(t *testing.T) {
	c := newGinContext(t)
	c.Request.Header.Set("x-app", "cli")

	applyClaudeCodeClientHints(c)

	assert.True(t, typ.GetClaudeCodeClientHints(c.Request.Context()).IsZero())
}

func TestApplyClaudeCodeClientHints_NoHeadersIsNoOp(t *testing.T) {
	c := newGinContext(t)

	applyClaudeCodeClientHints(c)

	assert.True(t, typ.GetClaudeCodeClientHints(c.Request.Context()).IsZero())
}

func TestApplyClaudeCodeClientHints_NilRequestIsNoOp(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	applyClaudeCodeClientHints(c) // must not panic
}

func TestApplyClientAnthropicHeaders_CapturesXAppAndDedupedBetas(t *testing.T) {
	c := newGinContext(t)
	c.Request.Header.Set("x-app", " cli ")
	c.Request.Header.Add("anthropic-beta", "claude-code-20250219, interleaved-thinking-2025-05-14")
	c.Request.Header.Add("anthropic-beta", "interleaved-thinking-2025-05-14, fast-mode-2026-02-01")

	applyClientAnthropicHeaders(c)

	got := typ.GetClientAnthropicHeaders(c.Request.Context())
	assert.Equal(t, "cli", got.XApp)
	assert.Equal(t, []string{"claude-code-20250219", "interleaved-thinking-2025-05-14", "fast-mode-2026-02-01"}, got.Betas)
}

func TestApplyClientAnthropicHeaders_NoHeadersIsNoOp(t *testing.T) {
	c := newGinContext(t)
	applyClientAnthropicHeaders(c)
	assert.True(t, typ.GetClientAnthropicHeaders(c.Request.Context()).IsZero())
}

func TestApplyClientAnthropicHeaders_NilRequestIsNoOp(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	applyClientAnthropicHeaders(c) // must not panic
}

func TestResolveRuleFlagsWithScenario_AttachesAnthropicHeadersOnlyForAnthropicSource(t *testing.T) {
	provider := &typ.Provider{UUID: "p1", AuthType: typ.AuthTypeAPIKey}

	cAnthropic := newGinContext(t)
	cAnthropic.Request.Header.Set("x-app", "cli")
	cAnthropic.Request.Header.Set("anthropic-beta", "claude-code-20250219")
	ResolveRuleFlagsWithScenario(cAnthropic, nil, typ.ScenarioClaudeCode, nil, protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, provider)
	got := typ.GetClientAnthropicHeaders(cAnthropic.Request.Context())
	assert.Equal(t, "cli", got.XApp)
	assert.Equal(t, []string{"claude-code-20250219"}, got.Betas)

	cOpenAI := newGinContext(t)
	cOpenAI.Request.Header.Set("x-app", "cli")
	cOpenAI.Request.Header.Set("anthropic-beta", "claude-code-20250219")
	ResolveRuleFlagsWithScenario(cOpenAI, nil, typ.ScenarioOpenAI, nil, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, provider)
	assert.True(t, typ.GetClientAnthropicHeaders(cOpenAI.Request.Context()).IsZero())
}
