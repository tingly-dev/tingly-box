package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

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

// The body gate runs before the transport adds the forwarded betas; it must be
// told about them, or cache_control.scope is stripped while its beta is sent.
func TestAnthropicClient_CacheScopeFollowsForwardedBeta(t *testing.T) {
	const scopeBeta = "prompt-caching-scope-2026-01-05"
	const body = `{"cache_control":{"type":"ephemeral","scope":"global"}}`

	run := func(betas []string, extra map[string]string, stream bool) (scope, header string) {
		var up []byte
		var h http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			up, _ = io.ReadAll(r.Body)
			h = r.Header.Clone()
			w.WriteHeader(http.StatusBadRequest) // only the request matters
		}))
		defer srv.Close()
		p := &typ.Provider{UUID: "p-scope", APIBase: srv.URL, AuthType: ai.AuthTypeAPIKey, Token: "sk-x"}
		c, err := NewAnthropicClient(p, "claude-x", typ.SessionID{})
		require.NoError(t, err)
		ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{ExtraHeaders: extra})
		ctx = typ.WithAnthropicInboundHeaders(ctx, typ.AnthropicInboundHeaders{Betas: betas})
		ctx = typ.WithClaudeCodeClientHints(ctx, typ.ClaudeCodeClientHints{BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(body))})
		req := &anthropic.BetaMessageNewParams{
			Model: "claude-x", MaxTokens: 1,
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
			Messages:     []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock("hi"))},
		}
		if stream {
			s := c.BetaMessagesNewStreaming(ctx, req)
			s.Next()
			require.Error(t, s.Err())
		} else {
			_, err = c.BetaMessagesNew(ctx, req)
			require.Error(t, err)
		}
		return gjson.GetBytes(up, "cache_control.scope").String(), h.Get("anthropic-beta")
	}

	for _, stream := range []bool{false, true} {
		scope, header := run([]string{scopeBeta}, nil, stream)
		assert.Equal(t, "global", scope, "stream=%v: kept with its beta", stream)
		assert.Equal(t, scopeBeta, header)

		scope, header = run([]string{"claude-code-20250219"}, nil, stream)
		assert.Empty(t, scope, "stream=%v: dropped without its beta", stream)
		assert.NotContains(t, header, scopeBeta)
	}

	scope, header := run([]string{scopeBeta}, map[string]string{"Anthropic-Beta": "rule-beta"}, false)
	assert.Empty(t, scope, "extra_headers replaced the beta, so the field goes too")
	assert.Equal(t, "rule-beta", header)
}

// dangerous-tool-use is accepted only by Anthropic's own API; a third-party
// Anthropic-compatible upstream rejects it, so only the official host gets it.
func TestForwardableBetas_OfficialOnlyBetas(t *testing.T) {
	official := &typ.Provider{APIBase: "https://api.anthropic.com", AuthType: ai.AuthTypeAPIKey}
	thirdParty := &typ.Provider{APIBase: "https://relay.example.com", AuthType: ai.AuthTypeAPIKey}
	oauth := &typ.Provider{APIBase: "https://api.anthropic.com", AuthType: ai.AuthTypeOAuth}

	in := []string{betaDangerousToolUse, "claude-code-20250219", "made-up-beta-1"}
	assert.Equal(t, []string{betaDangerousToolUse, "claude-code-20250219"}, allowlistedBetas(in, forwardableBetas(official)))
	assert.Equal(t, []string{"claude-code-20250219"}, allowlistedBetas(in, forwardableBetas(thirdParty)))
	assert.Nil(t, forwardableBetas(oauth), "only api_key chains forward inbound betas")
}

const safeguardsBody = `{"model":"claude-opus-4-8","max_tokens":64,
"messages":[
 {"role":"user","content":[{"type":"text","text":"run it"}]},
 {"role":"assistant","content":[{"type":"tool_use","id":"toolu_01AbC-xyz_123","name":"Bash","input":{"command":"ls"}}]},
 {"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01AbC-xyz_123","content":"a.txt"}]}],
"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"v":1}}]}`

// safeguards follows dangerous-tool-use through the generic api_key client: an
// official host gets both, a third-party host neither. Tool-use ids are never
// rewritten.
func TestAnthropicClient_SafeguardsFollowForwardedBeta(t *testing.T) {
	run := func(t *testing.T, apiBase string) (body []byte, beta string) {
		var h http.Header
		srv := captureServer(t, &body, &h)
		t.Cleanup(srv.Close)
		p := &typ.Provider{UUID: "p-sg", APIBase: apiBase, AuthType: ai.AuthTypeAPIKey, Token: "sk-x"}
		if apiBase == "" {
			p.APIBase = srv.URL
		}
		// NewAnthropicClient's assembly, dialing srv: the policy reads
		// p.APIBase, so an official APIBase is exercised without the network.
		c, err := newAnthropicClientWithTransport(p, srv.URL, anthropicProviderTransportChain(http.DefaultTransport, p), WireV1)
		require.NoError(t, err)
		c.forwardBetas = forwardableBetas(p)

		var req anthropic.BetaMessageNewParams
		require.NoError(t, json.Unmarshal([]byte(safeguardsBody), &req))
		ctx := typ.WithAnthropicInboundHeaders(context.Background(), typ.AnthropicInboundHeaders{Betas: []string{betaDangerousToolUse}})
		ctx = typ.WithClaudeCodeClientHints(ctx, typ.ClaudeCodeClientHints{BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(safeguardsBody))})
		_, err = c.BetaMessagesNew(ctx, &req)
		require.NoError(t, err)
		return body, h.Get("anthropic-beta")
	}

	t.Run("official", func(t *testing.T) {
		up, beta := run(t, "https://api.anthropic.com")
		assert.Contains(t, beta, betaDangerousToolUse)
		assert.JSONEq(t, `[{"type":"dangerous_tool_use","classifier_context":{"v":1}}]`, gjson.GetBytes(up, "safeguards").Raw)
		assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.1.content.0.id").String())
		assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.2.content.0.tool_use_id").String())
	})
	t.Run("third-party", func(t *testing.T) {
		up, beta := run(t, "")
		assert.NotContains(t, beta, betaDangerousToolUse)
		assert.False(t, gjson.GetBytes(up, "safeguards").Exists())
		assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.1.content.0.id").String())
	})
}
