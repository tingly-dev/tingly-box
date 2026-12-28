package servertest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// A noisy third-party reply to Claude Code's local auto-mode classifier must
// reach the client as the bare <severity> tag, and ordinary traffic must not
// be touched.
func TestAutoModeClassifierReplyShaping(t *testing.T) {
	ts := NewTestServer(t)
	upstream := NewMockProviderServer()
	t.Cleanup(upstream.Close)
	upstream.SetResponse("/v1/messages", MockResponse{StatusCode: 200, Body: map[string]any{
		"id": "msg-x", "type": "message", "role": "assistant", "model": "glm-4.6",
		"content": []map[string]any{
			{"type": "thinking", "thinking": "<severity>1</severity>", "signature": ""},
			{"type": "text", "text": "Let me think. The command is risky.\n<severity>85</severity>\nThanks!"},
		},
		"stop_reason": "end_turn",
		"usage":       map[string]any{"input_tokens": 3, "output_tokens": 9},
	}})
	require.NoError(t, ts.appConfig.AddProvider(&typ.Provider{
		UUID: "anthropic", Name: "anthropic", APIBase: upstream.GetURL(), APIStyle: ai.APIStyleAnthropic,
		Token: "sk-test", Enabled: true, Timeout: defaultMockProviderTimeoutSeconds,
	}))
	ts.EnsureLoadBalancingRule(t, "tingly", "glm-4.6", typ.ScenarioAnthropic, "anthropic")
	token := ts.appConfig.GetGlobalConfig().GetModelToken()

	post := func(body map[string]any) string {
		req, _ := http.NewRequest("POST", "/tingly/anthropic/v1/messages", CreateJSONBody(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		w := httptest.NewRecorder()
		ts.ginEngine.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code, w.Body.String())
		var m struct {
			Content []struct{ Type, Text string } `json:"content"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
		var sb strings.Builder
		for _, c := range m.Content {
			sb.WriteString(c.Type + ":" + c.Text + "|")
		}
		return sb.String()
	}
	msgs := []map[string]string{{"role": "user", "content": "<transcript>x</transcript>"}}

	got := post(map[string]any{"model": "tingly", "max_tokens": 64, "messages": msgs,
		"system": "You are a security monitor for autonomous AI coding agents. ..."})
	require.Equal(t, "text:<severity>85</severity>|", got)

	// Same prompt but with tools is ordinary traffic: untouched.
	got = post(map[string]any{"model": "tingly", "max_tokens": 64, "messages": msgs,
		"system": "You are a security monitor for autonomous AI coding agents. ...",
		"tools":  []map[string]any{{"name": "t", "description": "d", "input_schema": map[string]any{"type": "object"}}}})
	require.Contains(t, got, "Let me think")
}

// With the opt-in flag on, a request carrying `safeguards` gets
// `safeguard_results` for each tool_use; with it off (default) nothing is added.
func TestSafeguardResultsInjectionFlag(t *testing.T) {
	ts := NewTestServer(t)
	upstream := NewMockProviderServer()
	t.Cleanup(upstream.Close)
	upstream.SetResponse("/v1/messages", MockResponse{StatusCode: 200, Body: map[string]any{
		"id": "msg-x", "type": "message", "role": "assistant", "model": "glm-4.6",
		"content": []map[string]any{{"type": "tool_use", "id": "toolu_01A", "name": "Bash", "input": map[string]any{"command": "ls"}}},
		"stop_reason": "tool_use", "usage": map[string]any{"input_tokens": 3, "output_tokens": 9},
	}})
	require.NoError(t, ts.appConfig.AddProvider(&typ.Provider{
		UUID: "anthropic", Name: "anthropic", APIBase: upstream.GetURL(), APIStyle: ai.APIStyleAnthropic,
		Token: "sk-test", Enabled: true, Timeout: defaultMockProviderTimeoutSeconds,
	}))
	ts.EnsureLoadBalancingRule(t, "tingly", "glm-4.6", typ.ScenarioAnthropic, "anthropic")
	gc := ts.appConfig.GetGlobalConfig()
	token := gc.GetModelToken()

	post := func() string {
		body := map[string]any{"model": "tingly", "max_tokens": 64,
			"messages":   []map[string]string{{"role": "user", "content": "hi"}},
			"safeguards": []map[string]any{{"type": "dangerous_tool_use", "classifier_context": map[string]any{"v": 1}}}}
		req, _ := http.NewRequest("POST", "/tingly/anthropic/v1/messages", CreateJSONBody(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		w := httptest.NewRecorder()
		ts.ginEngine.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code, w.Body.String())
		return w.Body.String()
	}
	require.NotContains(t, post(), "safeguard_results", "off by default")

	require.NoError(t, gc.SetScenarioExtensions(typ.ScenarioAnthropic, map[string]interface{}{"safeguard_results": true}))
	out := post()
	require.Contains(t, out, `"safeguard_results"`)
	require.Contains(t, out, `"toolu_01A":{"reason":"error","type":"unavailable"}`, "no judge wired: never a pass")
	require.NotContains(t, out, "not_flagged")
}
