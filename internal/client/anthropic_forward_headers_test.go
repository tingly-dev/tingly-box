package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// upstreamHeaders runs one Messages call through a generic api_key
// AnthropicClient and returns the headers the upstream received.
func upstreamHeaders(t *testing.T, ctx context.Context) http.Header {
	t.Helper()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	p := &typ.Provider{UUID: "p-fwd", APIBase: srv.URL, AuthType: ai.AuthTypeAPIKey, Token: "sk-x"}
	c, err := NewAnthropicClient(p, "claude-x", typ.SessionID{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.MessagesNew(ctx, &anthropic.MessageNewParams{
		Model: "claude-x", MaxTokens: 1,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))},
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAnthropicClient_ForwardsXAppAndAllowlistedBetas(t *testing.T) {
	ctx := typ.WithAnthropicInboundHeaders(context.Background(), typ.AnthropicInboundHeaders{
		XApp:  "cli",
		Betas: []string{"claude-code-20250219", "interleaved-thinking-2025-05-14", "oauth-2025-04-20", "made-up-beta-1"},
	})
	h := upstreamHeaders(t, ctx)
	if h.Get("x-app") != "cli" {
		t.Errorf("x-app = %q, want cli", h.Get("x-app"))
	}
	if got := h.Get("anthropic-beta"); got != "claude-code-20250219,interleaved-thinking-2025-05-14" {
		t.Errorf("anthropic-beta = %q (oauth/unknown betas must be dropped)", got)
	}
}

func TestAnthropicClient_NoInboundHeadersNothingForwarded(t *testing.T) {
	h := upstreamHeaders(t, context.Background())
	if h.Get("x-app") != "" || h.Get("anthropic-beta") != "" {
		t.Errorf("unexpected headers x-app=%q beta=%q", h.Get("x-app"), h.Get("anthropic-beta"))
	}
}

func TestAnthropicClient_ExtraHeadersWinOverForwarded(t *testing.T) {
	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{ExtraHeaders: map[string]string{
		"X-App": "custom", "anthropic-beta": "rule-beta",
	}})
	ctx = typ.WithAnthropicInboundHeaders(ctx, typ.AnthropicInboundHeaders{XApp: "cli", Betas: []string{"claude-code-20250219"}})
	h := upstreamHeaders(t, ctx)
	if h.Get("x-app") != "custom" || h.Get("anthropic-beta") != "rule-beta" {
		t.Errorf("x-app=%q beta=%q, want rule values", h.Get("x-app"), h.Get("anthropic-beta"))
	}
}

func TestAnthropicClient_ForwardedBetaMergesWithContext1M(t *testing.T) {
	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{Context1M: true})
	ctx = typ.WithAnthropicInboundHeaders(ctx, typ.AnthropicInboundHeaders{Betas: []string{"claude-code-20250219"}})
	h := upstreamHeaders(t, ctx)
	if got := h.Get("anthropic-beta"); got != AnthropicContext1m+",claude-code-20250219" {
		t.Errorf("anthropic-beta = %q", got)
	}
}

// Chains that are not the generic Anthropic one (OpenAI/Google) never forward.
func TestRuleFlagTransport_ForwardOffByDefault(t *testing.T) {
	cap := &captureTransport{}
	rt := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	ctx := typ.WithAnthropicInboundHeaders(context.Background(), typ.AnthropicInboundHeaders{XApp: "cli", Betas: []string{"claude-code-20250219"}})
	if _, err := rt.RoundTrip(newReq(t, ctx, "")); err != nil {
		t.Fatal(err)
	}
	if cap.lastReq.Header.Get("x-app") != "" || cap.lastReq.Header.Get("anthropic-beta") != "" {
		t.Error("headers forwarded on a non-Anthropic chain")
	}
}
