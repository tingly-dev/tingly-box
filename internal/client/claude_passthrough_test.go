package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Claude Code members the SDK's typed params drop must follow their beta
// upstream, and only with it (.research/claude-code/2.1.328.md §6 G2).

const passthroughBody = `{"model":"claude-opus-4-8","max_tokens":64,"stream":false,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral","ttl":"1h"}}],
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"cache_control":{"type":"ephemeral","ttl":"1h","evict_on_complete":true},
"thinking":{"type":"adaptive","display":"highlights","block_binding":{"prefix_mismatch_behavior":"error"}},
"output_config":{"effort":"high","task_budget":{"type":"tokens","total":1000}},
"diagnostics":{"previous_message_id":null},
"resumption":{"type":"enabled"},
"program_use_case_id":"puc_1",
"thread":{"id":"thr_1"},
"fallback_credit_token":"fct_123",
"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}],
"tags":{"team":"a"}}`

// sendPassthrough decodes body like the server, applies the extras the way
// applyClaudeCodeClientHints does, and returns the upstream body and betas.
func sendPassthrough(t *testing.T, body string, inboundBetas []string) (upstream []byte, betas string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream, _ = io.ReadAll(r.Body)
		betas = r.Header.Get("anthropic-beta")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "x",
			"content": []map[string]any{{"type": "text", "text": "hi"}}, "stop_reason": "end_turn",
			"usage": map[string]any{"input_tokens": 1, "output_tokens": 1}})
	}))
	t.Cleanup(srv.Close)

	var req protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(body), &req))
	ctx := typ.WithClaudeCodeClientHints(context.Background(), typ.ClaudeCodeClientHints{
		Betas:      inboundBetas,
		BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(body)),
	})
	c := newTestClaudeClient(t, ctx, srv.URL)
	_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
	require.NoError(t, err)
	return upstream, betas
}

func TestClaudeClient_PassThroughFollowsBeta(t *testing.T) {
	up, betas := sendPassthrough(t, passthroughBody, []string{
		betaResumption, betaProgramUseCaseIDs, betaMessageThreads, betaPromptCachingEvict, betaFallbackCredit,
		"request-tags-2026-08-21", // gateway-only: dropped together with tags
	})

	for _, b := range []string{betaResumption, betaProgramUseCaseIDs, betaMessageThreads, betaPromptCachingEvict, betaFallbackCredit} {
		assert.Contains(t, betas, b)
	}
	assert.NotContains(t, betas, "request-tags", "request tags never reach the upstream")

	assert.JSONEq(t, `{"type":"enabled"}`, gjson.GetBytes(up, "resumption").Raw)
	assert.Equal(t, "puc_1", gjson.GetBytes(up, "program_use_case_id").String())
	assert.Equal(t, "thr_1", gjson.GetBytes(up, "thread.id").String())
	assert.True(t, gjson.GetBytes(up, "cache_control.evict_on_complete").Bool())
	assert.Equal(t, "1h", gjson.GetBytes(up, "cache_control.ttl").String())
	assert.Equal(t, "fct_123", gjson.GetBytes(up, "fallback_credit_token").String(), "typed field, paired with fallback-credit")

	// Already carried by the typed params: must keep surviving.
	assert.Equal(t, "highlights", gjson.GetBytes(up, "thinking.display").String())
	assert.Equal(t, "error", gjson.GetBytes(up, "thinking.block_binding.prefix_mismatch_behavior").String())
	assert.Equal(t, int64(1000), gjson.GetBytes(up, "output_config.task_budget.total").Int())
	assert.True(t, gjson.GetBytes(up, "diagnostics").Exists())

	// Not replayed: tags are gateway-only, safeguards need their beta (dangerous-tool-use).
	assert.False(t, gjson.GetBytes(up, "tags").Exists())
	assert.False(t, gjson.GetBytes(up, "safeguards").Exists())
}

func TestClaudeClient_PassThroughWithoutBetaDropsField(t *testing.T) {
	// The inbound client sent the members but not their betas (a client that
	// is not really Claude Code): neither half may leak upstream.
	up, betas := sendPassthrough(t, passthroughBody, nil)
	for _, b := range []string{betaResumption, betaProgramUseCaseIDs, betaMessageThreads, betaPromptCachingEvict} {
		assert.NotContains(t, betas, b)
	}
	for _, f := range []string{"resumption", "program_use_case_id", "thread", "cache_control.evict_on_complete"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
	assert.Equal(t, "1h", gjson.GetBytes(up, "cache_control.ttl").String(), "typed members are untouched")
}

func TestClaudeClient_GatewayOnlyFieldsDroppedWithoutBodyExtras(t *testing.T) {
	// tags/safeguards alone leave BodyExtras empty; the v2 SDK keeps them as
	// extra fields, so they must be stripped even when there is nothing to replay.
	const body = `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"tags":{"team":"a"},"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}]}`
	up, _ := sendPassthrough(t, body, nil)
	for _, f := range []string{"tags", "safeguards"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
}

func TestClaudeClient_TypedThreadFollowsBeta(t *testing.T) {
	// v2 models thread as a union, so {type:create} lands on the typed field
	// rather than in extras; it must still follow message-threads.
	const body = `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"thread":{"type":"create"}}`

	up, betas := sendPassthrough(t, body, nil)
	assert.NotContains(t, betas, betaMessageThreads)
	assert.False(t, gjson.GetBytes(up, "thread").Exists(), "thread needs its beta")

	up, betas = sendPassthrough(t, body, []string{betaMessageThreads})
	assert.Contains(t, betas, betaMessageThreads)
	assert.Equal(t, "create", gjson.GetBytes(up, "thread.type").String())
}

func TestExtractClaudeCodeBodyExtras(t *testing.T) {
	got := typ.ExtractClaudeCodeBodyExtras([]byte(passthroughBody))
	var names []string
	for k := range got {
		names = append(names, k)
	}
	assert.ElementsMatch(t, []string{"resumption", "program_use_case_id", "thread", "cache_control", "safeguards"}, names)
	assert.Nil(t, typ.ExtractClaudeCodeBodyExtras([]byte(`{"model":"m","resumption":null}`)))
	assert.Nil(t, typ.ExtractClaudeCodeBodyExtras([]byte(`not json`)))
	assert.False(t, strings.Contains(string(got["cache_control"]), "tags"))
}

// ---------------------------------------------------------------------------
// Non-native upstream paths: the v2 SDK keeps every unknown top-level member as
// an extra field, so without a send-side gate the legacy Claude client and the
// generic Anthropic client forward gateway-only members and beta-gated members
// that carry no beta.
// ---------------------------------------------------------------------------

const apiKeyPassthroughBody = `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"temperature":0.2,"top_p":0.9,
"cache_control":{"type":"ephemeral","ttl":"1h","scope":"global","evict_on_complete":true},
"thinking":{"type":"adaptive","display":"highlights","block_binding":{"prefix_mismatch_behavior":"error"}},
"output_config":{"effort":"high","task_budget":{"type":"tokens","total":1000}},
"diagnostics":{"previous_message_id":null},
"resumption":{"type":"enabled"},
"program_use_case_id":"puc_1",
"thread":{"type":"create"},
"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}],
"tags":{"team":"a"}}`

// newTestLegacyClaudeClient builds the non-native Claude client (no
// claude_code_version rule flag): the static anthropic-beta header and no
// per-request beta composition.
func newTestLegacyClaudeClient(t *testing.T, ctx context.Context, apiBase string) *ClaudeClient {
	t.Helper()
	provider := &typ.Provider{
		Name:        "test-claude-legacy",
		APIBase:     apiBase,
		AuthType:    ai.AuthTypeOAuth,
		OAuthDetail: &ai.OAuthDetail{AccessToken: "sk-ant-oat01-testtoken"},
	}
	c, err := NewClaudeClient(ctx, provider, "claude-sonnet-4-6", typ.SessionID{Value: "sess"})
	require.NoError(t, err)
	require.False(t, c.native)
	return c
}

// newTestAPIKeyAnthropicClient builds the generic api_key Anthropic client.
func newTestAPIKeyAnthropicClient(t *testing.T, apiBase string) *AnthropicClient {
	t.Helper()
	provider := &typ.Provider{Name: "test-api-key", APIBase: apiBase, AuthType: ai.AuthTypeAPIKey, Token: "sk-ant-api03-test"}
	c, err := NewAnthropicClient(provider, "claude-sonnet-4-6", typ.SessionID{})
	require.NoError(t, err)
	return c
}

func captureServer(t *testing.T, body *[]byte, header *http.Header) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body != nil {
			*body, _ = io.ReadAll(r.Body)
		}
		if header != nil {
			*header = r.Header.Clone()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "x",
			"content": []map[string]any{{"type": "text", "text": "hi"}}, "stop_reason": "end_turn",
			"usage": map[string]any{"input_tokens": 1, "output_tokens": 1}})
	}))
}

func TestClaudeClient_LegacyPathStripsUngatedExtras(t *testing.T) {
	var up []byte
	var header http.Header
	srv := captureServer(t, &up, &header)
	t.Cleanup(srv.Close)

	var req protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(apiKeyPassthroughBody), &req))
	// The inbound client sent the gated betas; the legacy path never forwards
	// them, so their fields must not survive either.
	ctx := typ.WithClaudeCodeClientHints(context.Background(), typ.ClaudeCodeClientHints{
		Betas:      []string{betaResumption, betaProgramUseCaseIDs, "request-tags-2026-08-21"},
		BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(apiKeyPassthroughBody)),
	})
	c := newTestLegacyClaudeClient(t, ctx, srv.URL)
	_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
	require.NoError(t, err)

	betas := header.Get("anthropic-beta")
	for _, b := range []string{betaResumption, betaProgramUseCaseIDs, betaMessageThreads, betaPromptCachingEvict} {
		assert.NotContains(t, betas, b)
	}
	for _, f := range []string{"tags", "safeguards", "resumption", "program_use_case_id", "thread", "cache_control.evict_on_complete"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
	// prompt-caching-scope is in the static header, so scope stays.
	assert.Equal(t, "global", gjson.GetBytes(up, "cache_control.scope").String())
	assert.Equal(t, "1h", gjson.GetBytes(up, "cache_control.ttl").String())
	// Sampling params (the reason the SDK keeps extras at all) still go.
	assert.Equal(t, 0.2, gjson.GetBytes(up, "temperature").Float())
	assert.Equal(t, 0.9, gjson.GetBytes(up, "top_p").Float())
}

func TestAnthropicClient_APIKeyPathStripsUngatedExtras(t *testing.T) {
	var up []byte
	var header http.Header
	srv := captureServer(t, &up, &header)
	t.Cleanup(srv.Close)

	var req protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(apiKeyPassthroughBody), &req))
	c := newTestAPIKeyAnthropicClient(t, srv.URL)
	_, err := c.BetaMessagesNew(context.Background(), req.BetaMessageNewParams)
	require.NoError(t, err)

	assert.Empty(t, header.Get("anthropic-beta"), "the generic client sends no betas")
	for _, f := range []string{"tags", "safeguards", "resumption", "program_use_case_id", "thread", "cache_control.evict_on_complete", "cache_control.scope"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
	assert.Equal(t, "1h", gjson.GetBytes(up, "cache_control.ttl").String())
	assert.Equal(t, 0.2, gjson.GetBytes(up, "temperature").Float())
	assert.Equal(t, 0.9, gjson.GetBytes(up, "top_p").Float())
}

func TestAnthropicClient_APIKeyPathReplaysGatedFieldWithItsBeta(t *testing.T) {
	var up []byte
	srv := captureServer(t, &up, nil)
	t.Cleanup(srv.Close)

	var req protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(apiKeyPassthroughBody), &req))
	req.Betas = []anthropic.AnthropicBeta{betaResumption, betaMessageThreads, betaPromptCachingScope}
	ctx := typ.WithClaudeCodeClientHints(context.Background(), typ.ClaudeCodeClientHints{
		BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(apiKeyPassthroughBody)),
	})
	c := newTestAPIKeyAnthropicClient(t, srv.URL)
	_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
	require.NoError(t, err)

	// A request that does carry the beta keeps the paired field.
	assert.JSONEq(t, `{"type":"enabled"}`, gjson.GetBytes(up, "resumption").Raw)
	assert.Equal(t, "create", gjson.GetBytes(up, "thread.type").String())
	assert.Equal(t, "global", gjson.GetBytes(up, "cache_control.scope").String())
	// Members whose beta is absent still go.
	assert.False(t, gjson.GetBytes(up, "program_use_case_id").Exists())
	assert.False(t, gjson.GetBytes(up, "cache_control.evict_on_complete").Exists())
	assert.False(t, gjson.GetBytes(up, "tags").Exists())
	assert.False(t, gjson.GetBytes(up, "safeguards").Exists())
}

func TestAnthropicClient_MessagesPathStripsUngatedExtras(t *testing.T) {
	var up []byte
	srv := captureServer(t, &up, nil)
	t.Cleanup(srv.Close)

	const body = `{"model":"claude-opus-4-8","max_tokens":64,
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"temperature":0.2,"tags":{"team":"a"},"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}],
"resumption":{"type":"enabled"},"cache_control":{"type":"ephemeral","evict_on_complete":true}}`
	var req protocol.AnthropicMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(body), &req))
	c := newTestAPIKeyAnthropicClient(t, srv.URL)
	_, err := c.MessagesNew(context.Background(), req.MessageNewParams)
	require.NoError(t, err)

	for _, f := range []string{"tags", "safeguards", "resumption", "cache_control.evict_on_complete"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
	assert.Equal(t, 0.2, gjson.GetBytes(up, "temperature").Float())
}

func TestAnthropicClient_CountTokensStripsUngatedExtras(t *testing.T) {
	var up []byte
	srv := captureServer(t, &up, nil)
	t.Cleanup(srv.Close)

	const body = `{"model":"claude-opus-4-8",
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"tags":{"team":"a"},"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}],
"cache_control":{"type":"ephemeral","evict_on_complete":true}}`
	var req anthropic.BetaMessageCountTokensParams
	require.NoError(t, json.Unmarshal([]byte(body), &req))
	c := newTestAPIKeyAnthropicClient(t, srv.URL)
	_, err := c.BetaMessagesCountTokens(context.Background(), &req)
	require.NoError(t, err)

	for _, f := range []string{"tags", "safeguards", "cache_control.evict_on_complete"} {
		assert.False(t, gjson.GetBytes(up, f).Exists(), f)
	}
}

func TestClaudeClient_TypedFallbackFollowsBeta(t *testing.T) {
	const body = `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"fallback_credit_token":"fct_1","fallbacks":[{"model":"claude-sonnet-4-6"}]}`

	up, betas := sendPassthrough(t, body, nil)
	assert.NotContains(t, betas, betaFallbackCredit)
	assert.NotContains(t, betas, betaServerSideFallback)
	assert.False(t, gjson.GetBytes(up, "fallback_credit_token").Exists(), "needs fallback-credit")
	assert.False(t, gjson.GetBytes(up, "fallbacks").Exists(), "needs server-side-fallback")

	up, betas = sendPassthrough(t, body, []string{betaFallbackCredit, betaServerSideFallback})
	assert.Contains(t, betas, betaFallbackCredit)
	assert.Equal(t, "fct_1", gjson.GetBytes(up, "fallback_credit_token").String())
	assert.Equal(t, "claude-sonnet-4-6", gjson.GetBytes(up, "fallbacks.0.model").String())
}

// The transport can add betas after the body gate (the inbound allowlist a
// proxy forwards, #3201). ForwardedAnthropicBetas is how the gate learns about
// them so it does not strip a field whose beta is about to be sent.
func TestAnthropicClient_ForwardedBetaKeepsCacheScope(t *testing.T) {
	const body = `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
"cache_control":{"type":"ephemeral","ttl":"1h","scope":"global"}}`

	run := func(ctx context.Context) []byte {
		var up []byte
		srv := captureServer(t, &up, nil)
		t.Cleanup(srv.Close)
		var req protocol.AnthropicBetaMessagesRequest
		require.NoError(t, json.Unmarshal([]byte(body), &req))
		c := newTestAPIKeyAnthropicClient(t, srv.URL)
		ctx = typ.WithClaudeCodeClientHints(ctx, typ.ClaudeCodeClientHints{
			BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(body)),
		})
		_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
		require.NoError(t, err)
		return up
	}

	up := run(context.Background())
	assert.False(t, gjson.GetBytes(up, "cache_control.scope").Exists(), "stripped without the beta")
	assert.Equal(t, "1h", gjson.GetBytes(up, "cache_control.ttl").String())

	up = run(typ.WithForwardedAnthropicBetas(context.Background(), []string{betaPromptCachingScope}))
	assert.Equal(t, "global", gjson.GetBytes(up, "cache_control.scope").String(), "kept when the transport forwards its beta")
}
