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

// The decoder stashes the body members the typed params drop; the hints carry
// them to the Claude OAuth client together with the 2.1.328 request headers.
func TestApplyClaudeCodeClientHints_CarriesBodyExtrasAndFirstPartyHeaders(t *testing.T) {
	c := newGinContext(t)
	c.Request.Header.Set("x-claude-1p-request-class", "background-task")
	c.Request.Header.Set("x-claude-code-prompt-id", "569cda3b-ee9e-4129-a332-48aed6b554a3")
	stashClaudeCodeBodyExtras(c, []byte(`{"model":"m","resumption":{"type":"enabled"},"tags":{"a":"b"},"cache_control":{"type":"ephemeral","evict_on_complete":true}}`))

	applyClaudeCodeClientHints(c)

	got := typ.GetClaudeCodeClientHints(c.Request.Context())
	assert.Equal(t, "background-task", got.FirstPartyRequestClass)
	assert.Equal(t, "569cda3b-ee9e-4129-a332-48aed6b554a3", got.PromptID)
	assert.JSONEq(t, `{"type":"enabled"}`, string(got.BodyExtras["resumption"]))
	assert.Contains(t, string(got.BodyExtras["cache_control"]), "evict_on_complete")
	assert.NotContains(t, got.BodyExtras, "tags", "tags are gateway-only and never replayed")
}

func TestApplyClaudeCodeClientHints_NoExtrasIsNoOp(t *testing.T) {
	c := newGinContext(t)
	stashClaudeCodeBodyExtras(c, []byte(`{"model":"m"}`))
	applyClaudeCodeClientHints(c)
	assert.True(t, typ.GetClaudeCodeClientHints(c.Request.Context()).IsZero())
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

// The classifier context stays readable in the request context (for both the
// current and the legacy shape) regardless of what the upstream receives.
func TestApplyClaudeCodeClientHints_ExposesAutoModeSafeguards(t *testing.T) {
	c := newGinContext(t)
	stashClaudeCodeBodyExtras(c, []byte(`{"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"k":"v"}}]}`))
	applyClaudeCodeClientHints(c)
	got := typ.GetAutoModeSafeguards(c.Request.Context())
	assert.Len(t, got, 1)
	assert.JSONEq(t, `{"k":"v"}`, string(got[0].ClassifierContext))

	c = newGinContext(t)
	stashClaudeCodeBodyExtras(c, []byte(`{"safeguards":[{"type":"auto_mode"}]}`))
	applyClaudeCodeClientHints(c)
	got = typ.GetAutoModeSafeguards(c.Request.Context())
	assert.Len(t, got, 1)
	assert.Equal(t, typ.SafeguardAutoMode, got[0].Type)
}
