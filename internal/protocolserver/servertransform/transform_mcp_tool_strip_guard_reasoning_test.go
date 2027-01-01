package servertransform

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

func TestStripOpenAIChatDisabledMCP_PreservesAssistantExtras(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   any
		present bool
	}{
		{"omitted", nil, false},
		{"null", nil, true},
		{"empty", "", true},
		{"unicode", "synthetic 测试\n\"quoted\"", true},
		{"long", strings.Repeat("synthetic ", 1024), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assistant := map[string]any{
				"role": "assistant", "content": "control", "unknown_client_field": "not accepted",
				"tool_calls": []any{
					map[string]any{"id": "call_mcp", "type": "function", "function": map[string]any{"name": "tingly_box_mcp__test__disabled", "arguments": "{}"}},
					map[string]any{"id": "call_normal", "type": "function", "function": map[string]any{"name": "normal_tool", "arguments": "{}"}},
				},
			}
			if tc.present {
				assistant["reasoning_content"] = tc.value
			}
			body, err := json.Marshal(map[string]any{
				"model": "test-model", "reasoning_effort": "high",
				"messages": []any{
					assistant,
					map[string]any{"role": "tool", "tool_call_id": "call_mcp", "content": "old disabled result"},
					map[string]any{"role": "tool", "tool_call_id": "call_normal", "content": "normal result"},
					map[string]any{"role": "assistant", "content": "done", "reasoning_content": "unaffected turn"},
				},
			})
			require.NoError(t, err)
			var req protocol.OpenAIChatCompletionRequest
			require.NoError(t, json.Unmarshal(body, &req))
			original := req.Messages[0].OfAssistant
			extras := original.ExtraFields()
			if extras == nil {
				extras = make(map[string]any)
			}
			// An extension attached by a trusted transform, not arbitrary input.
			extras["synthetic_extension"] = "keep"
			original.SetExtraFields(extras)

			hits, removed := stripOpenAIChatDisabledMCP(req.ChatCompletionNewParams, nil, true)
			require.Equal(t, 1, hits)
			require.Equal(t, 2, removed) // Disabled call and its previous result.
			raw, err := json.Marshal(req.Messages)
			require.NoError(t, err)
			var messages []map[string]any
			require.NoError(t, json.Unmarshal(raw, &messages))
			require.Len(t, messages, 4)
			got := messages[0]
			value, present := got["reasoning_content"]
			require.Equal(t, tc.present, present, "reasoning_content presence changed")
			require.Equal(t, tc.value, value, "reasoning_content value changed")
			require.Equal(t, "keep", got["synthetic_extension"])
			require.NotContains(t, got, "unknown_client_field")
			require.Equal(t, "control", got["content"])
			calls := got["tool_calls"].([]any)
			require.Len(t, calls, 1)
			require.Equal(t, "call_normal", calls[0].(map[string]any)["id"])
			require.Equal(t, "call_mcp", messages[1]["tool_call_id"])
			require.Contains(t, messages[1]["content"], "calling disabled tools:")
			require.Equal(t, "normal result", messages[2]["content"])
			require.Equal(t, "call_normal", messages[2]["tool_call_id"])
			require.Equal(t, "unaffected turn", messages[3]["reasoning_content"])
			require.Equal(t, "high", string(req.ReasoningEffort))

			// Rebuilt messages must not share their mutable extras map.
			req.Messages[0].OfAssistant.ExtraFields()["synthetic_extension"] = "changed"
			require.Equal(t, "keep", original.ExtraFields()["synthetic_extension"])
		})
	}
}

func TestStripOpenAIChatDisabledMCP_DoesNotRestoreToolCallOverride(t *testing.T) {
	msg := openai.AssistantMessage("control")
	msg.OfAssistant.SetExtraFields(map[string]any{
		"reasoning_content": "synthetic history",
		"tool_calls": []any{map[string]any{
			"id": "call_mcp", "type": "function",
			"function": map[string]any{"name": "tingly_box_mcp__test__disabled", "arguments": "{}"},
		}},
	})
	req := &openai.ChatCompletionNewParams{Messages: []openai.ChatCompletionMessageParamUnion{msg}}
	hits, removed := stripOpenAIChatDisabledMCP(req, nil, true)
	require.Equal(t, 1, hits)
	require.Equal(t, 1, removed)
	raw, err := json.Marshal(req.Messages[0])
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	require.NotContains(t, got, "tool_calls")
	require.Equal(t, "synthetic history", got["reasoning_content"])
}
