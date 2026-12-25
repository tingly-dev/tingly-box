package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatReasoningHistoryRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   any
		present bool
	}{
		{"missing", nil, false}, {"null", nil, true}, {"empty", "", true},
		{"unicode", "synthetic 测试\n\"quoted\"", true}, {"long", strings.Repeat("synthetic ", 1024), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assistant := map[string]any{"role": "assistant", "content": "control", "unknown_internal": "must-not-forward", "tool_calls": []any{map[string]any{"id": "call_test", "type": "function", "function": map[string]any{"name": "test", "arguments": "{}"}}}}
			if tc.present {
				assistant["reasoning_content"] = tc.value
			}
			original := map[string]any{"model": "test-model", "reasoning_effort": "high", "stream": true, "messages": []any{map[string]any{"role": "user", "content": "synthetic"}, assistant, map[string]any{"role": "tool", "tool_call_id": "call_test", "content": "ok"}, map[string]any{"role": "assistant", "content": "done", "reasoning_content": "second turn"}}}
			raw, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			// A second round-trip models re-decoding the failover template.
			for pass := 0; pass < 2; pass++ {
				var req OpenAIChatCompletionRequest
				if err = json.Unmarshal(raw, &req); err != nil {
					t.Fatal(err)
				}
				raw, err = json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				var got map[string]any
				if err = json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				messages := got["messages"].([]any)
				m := messages[1].(map[string]any)
				value, present := m["reasoning_content"]
				if present != tc.present || value != tc.value {
					t.Fatalf("pass %d: reasoning_content presence/value changed", pass)
				}
				if m["content"] != "control" || m["tool_calls"] == nil || messages[2].(map[string]any)["tool_call_id"] != "call_test" {
					t.Fatal("message history changed")
				}
				if _, ok := m["unknown_internal"]; ok {
					t.Fatal("unrelated extension forwarded")
				}
				if messages[3].(map[string]any)["reasoning_content"] != "second turn" {
					t.Fatal("non-tool assistant reasoning lost")
				}
				if got["reasoning_effort"] != "high" || got["stream"] != true {
					t.Fatal("request controls changed")
				}
			}
		})
	}
}

func TestChatReasoningHistoryRejectsInvalidTypes(t *testing.T) {
	for _, value := range []string{`42`, `true`, `[]`, `{}`} {
		var req OpenAIChatCompletionRequest
		err := json.Unmarshal([]byte(`{"model":"test","messages":[{"role":"assistant","content":"ok","reasoning_content":`+value+`}]}`), &req)
		if err == nil {
			t.Fatalf("accepted invalid reasoning_content: %s", value)
		}
	}
}
