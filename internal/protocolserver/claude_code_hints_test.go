package protocolserver

import (
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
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

func TestApplyAnthropicInboundHeaders(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	c.Request.Header.Set("x-app", "cli")
	c.Request.Header.Add("anthropic-beta", "claude-code-20250219, foo")
	applyAnthropicInboundHeaders(c)
	h := typ.GetAnthropicInboundHeaders(c.Request.Context())
	if h.XApp != "cli" || len(h.Betas) != 2 {
		t.Fatalf("got %+v", h)
	}
}

// Only Anthropic-protocol inbound attaches the headers.
func TestResolveRuleFlags_AnthropicInboundHeadersGatedByProtocol(t *testing.T) {
	for src, want := range map[protocol.APIType]bool{
		protocol.TypeAnthropicBeta: true, protocol.TypeAnthropicV1: true, protocol.TypeOpenAIChat: false,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", nil)
		c.Request.Header.Set("x-app", "cli")
		ResolveRuleFlagsWithScenario(c, nil, "", nil, src, protocol.TypeAnthropicBeta, nil)
		if got := typ.GetAnthropicInboundHeaders(c.Request.Context()).XApp == "cli"; got != want {
			t.Errorf("source %v: attached=%v want %v", src, got, want)
		}
	}
}
