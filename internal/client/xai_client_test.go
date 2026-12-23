package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Exercise the real SDK path used by model discovery and probes: installing a
// newer local grok binary cannot change the compatibility headers on this path.
func TestXAIClientCompatibilityHeaders(t *testing.T) {
	var paths []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		for key, want := range map[string]string{
			"Authorization": "Bearer oauth-token", "X-XAI-Token-Auth": "xai-grok-cli",
			"x-grok-client-version": "1.0.106", "x-grok-client-identifier": "grok-shell",
			"x-authenticateresponse": "authenticate-response", "User-Agent": "grok-shell/1.0.106",
		} {
			if got := r.Header.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"grok-build","object":"model"}]}`))
		} else {
			var body struct {
				Stream bool `json:"stream"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"model\":\"grok-build\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"}}]}\n\ndata: [DONE]\n\n"))
				return
			}
			_, _ = w.Write([]byte(`{"id":"test","object":"chat.completion","model":"grok-build","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`))
		}
	}))
	defer s.Close()
	p := &typ.Provider{UUID: "xai-compat", APIBase: s.URL + "/v1", APIStyle: protocol.APIStyleOpenAI, AuthType: ai.AuthTypeOAuth,
		OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "oauth-token"}}
	c, err := NewXAIClient(p, "grok-build", typ.SessionID{})
	require.NoError(t, err)
	defer c.Close()
	ctx := typ.WithClientUserAgent(context.Background(), "codex/1.0")
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{CustomUserAgent: "RuleUA/1.0"})
	_, err = c.ListModels(ctx)
	require.NoError(t, err)
	_, err = c.ChatCompletionsNew(ctx, openai.ChatCompletionNewParams{
		Model: "grok-build", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("Hello")},
	})
	require.NoError(t, err)
	stream := c.ChatCompletionsNewStreaming(ctx, openai.ChatCompletionNewParams{
		Model: "grok-build", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("Hello")},
	})
	defer stream.Close()
	require.True(t, stream.Next())
	require.Equal(t, "OK", stream.Current().Choices[0].Delta.Content)
	require.False(t, stream.Next())
	require.NoError(t, stream.Err())
	require.Equal(t, []string{"/v1/models", "/v1/chat/completions", "/v1/chat/completions"}, paths)
}

// A version flag must recover an outdated-version rejection without changing
// a pooled client's default or other rules using that client.
func TestXAIClientRuleVersionOverride(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version := r.Header.Get("x-grok-client-version")
		if ua := r.Header.Get("User-Agent"); ua != "grok-shell/"+version {
			t.Errorf("UA = %q for version %s", ua, version)
		}
		w.Header().Set("Content-Type", "application/json")
		if version != "2.0.0" {
			w.WriteHeader(http.StatusUpgradeRequired)
			_, _ = w.Write([]byte(`{"error":{"message":"CLI version outdated"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"ok","object":"chat.completion","choices":[]}`))
	}))
	defer s.Close()
	p := &typ.Provider{UUID: "xai-rule-version", APIBase: s.URL + "/v1", APIStyle: protocol.APIStyleOpenAI,
		AuthType: ai.AuthTypeOAuth, OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "token"}}
	c, err := NewXAIClient(p, "grok-build", typ.SessionID{})
	require.NoError(t, err)
	defer c.Close()
	for _, version := range []string{"", "2.0.0", "", "bad\r\nversion", "2.0.0"} {
		ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{GrokCLIVersion: version, CustomUserAgent: "unrelated-UA"})
		_, err := c.ChatCompletionsNew(ctx, openai.ChatCompletionNewParams{
			Model: "grok-build", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("Hi")},
		})
		if version == "2.0.0" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "426")
		}
	}
}
