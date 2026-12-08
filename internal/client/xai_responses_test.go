package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestXAIResponses(t *testing.T) {
	const reply = `{"id":"resp_grok","object":"response","status":"completed","model":"grok-build","output":[{"type":"function_call","id":"fc_2","call_id":"call_2","name":"lookup","arguments":"{}","status":"completed"}]}`
	for _, version := range []string{"", "2.0.0"} {
		t.Run("version="+version, func(t *testing.T) {
			wantVersion := version
			if wantVersion == "" {
				wantVersion = "1.0.106"
			}
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
					t.Errorf("unexpected endpoint: %s %s", r.Method, r.URL)
				}
				for name, value := range map[string]string{
					"Authorization": "Bearer token", "x-grok-client-version": wantVersion,
					"User-Agent": "grok-shell/" + wantVersion, "X-XAI-Token-Auth": "xai-grok-cli",
					"x-authenticateresponse": "authenticate-response",
				} {
					if got := r.Header.Get(name); got != value {
						t.Errorf("%s=%q, want %q", name, got, value)
					}
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				if body["previous_response_id"] != "resp_previous" {
					t.Errorf("lost continuation: %+v", body)
				}
				input, ok := body["input"].([]any)
				if !ok || len(input) != 1 || input[0].(map[string]any)["call_id"] != "call_1" {
					t.Errorf("lost tool output: %+v", body["input"])
				}
				if tools, ok := body["tools"].([]any); !ok || len(tools) != 1 {
					t.Errorf("lost tools: %+v", body["tools"])
				}
				if body["stream"] == true {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"sequence_number\":1,\"response\":%s}\n\ndata: [DONE]\n\n", reply)
				} else {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, reply)
				}
			}))
			defer s.Close()
			p := &typ.Provider{UUID: "grok-responses-" + version, APIBase: s.URL + "/v1", APIStyle: protocol.APIStyleOpenAI,
				AuthType: ai.AuthTypeOAuth, OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "token"}}
			c, err := NewXAIClient(p, "grok-build", typ.SessionID{})
			require.NoError(t, err)
			defer c.Close()
			ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{GrokCLIVersion: version})
			var req responses.ResponseNewParams
			require.NoError(t, json.Unmarshal([]byte(`{"model":"grok-build","previous_response_id":"resp_previous","input":[{"type":"function_call_output","call_id":"call_1","output":"done"}],"tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{}}}]}`), &req))
			res, err := c.ResponsesNew(ctx, req)
			require.NoError(t, err)
			require.Equal(t, "resp_grok", res.ID)
			require.Equal(t, "function_call", res.Output[0].Type)
			stream := c.ResponsesNewStreaming(ctx, req)
			require.NotNil(t, stream)
			defer stream.Close()
			require.True(t, stream.Next())
			require.Equal(t, "response.completed", stream.Current().Type)
			require.False(t, stream.Next())
			require.NoError(t, stream.Err())
			require.Equal(t, int32(2), hits.Load())
		})
	}
}

func TestXAIResponsesUpstreamError(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"message":"quota exhausted","type":"rate_limit_error"}}`)
	}))
	defer s.Close()
	p := &typ.Provider{UUID: "grok-responses-error", APIBase: s.URL + "/v1", AuthType: ai.AuthTypeOAuth,
		OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "token"}}
	c, err := NewXAIClient(p, "grok-build", typ.SessionID{})
	require.NoError(t, err)
	defer c.Close()
	_, err = c.ResponsesNew(context.Background(), responses.ResponseNewParams{Model: "grok-build"})
	var apiErr *openai.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, 429, apiErr.StatusCode)
	require.Equal(t, "quota exhausted", apiErr.Message)
	stream := c.ResponsesNewStreaming(context.Background(), responses.ResponseNewParams{Model: "grok-build"})
	defer stream.Close()
	require.False(t, stream.Next())
	require.ErrorAs(t, stream.Err(), &apiErr)
	require.Equal(t, 429, apiErr.StatusCode)
	require.Equal(t, "quota exhausted", apiErr.Message)
}
