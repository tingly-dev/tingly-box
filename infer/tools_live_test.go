package infer

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const weather = `[{"type":"function","function":{"name":"get_weather","description":"Get current weather in a city.","parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}]`

func TestToolCheckpoint(t *testing.T) {
	for _, key := range []string{"TINGLY_QWEN", "TINGLY_QWEN3", "TINGLY_QWEN35"} {
		t.Run(key, func(t *testing.T) {
			path := os.Getenv(key)
			if path == "" {
				t.Skip("set " + key)
			}
			m, err := OpenCPU(path)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			h := m.Handler()
			messages := []Message{{Role: "user", Content: "Call get_weather with city Paris. Use the tool."}}
			post := func(stream bool, choice any, maxTokens int) string {
				t.Helper()
				data, err := json.Marshal(map[string]any{"model": m.ID(), "messages": messages, "max_tokens": maxTokens, "tools": json.RawMessage(weather), "tool_choice": choice, "stream": stream})
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(data))))
				if w.Code != 200 || strings.Contains(w.Body.String(), "server_error") {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
				return w.Body.String()
			}
			var out struct {
				Choices []struct {
					Message Message
					Reason  string `json:"finish_reason"`
				}
			}
			raw := post(false, "required", 80)
			if json.Unmarshal([]byte(raw), &out) != nil || len(out.Choices) != 1 || out.Choices[0].Reason != "tool_calls" || len(out.Choices[0].Message.ToolCalls) != 1 {
				t.Fatal(raw)
			}
			reply := out.Choices[0].Message
			call := reply.ToolCalls[0]
			var args struct{ City string }
			if call.ID == "" || call.Function.Name != "get_weather" || reply.Content != "" || json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || args.City != "Paris" {
				t.Fatal(raw)
			}
			t.Log(call.Function)
			if m.ID() == Qwen35ID {
				t.Logf("native XML template: %t", m.template.DeclaresNativeTools())
				auto := post(false, "auto", 96)
				if !strings.Contains(auto, `"finish_reason":"tool_calls"`) || !strings.Contains(auto, "Paris") || !strings.Contains(auto, "get_weather") {
					t.Fatal(auto)
				}
			}
			stream := post(true, json.RawMessage(`{"type":"function","function":{"name":"get_weather"}}`), 80)
			if !strings.Contains(stream, `"finish_reason":"tool_calls"`) || !strings.Contains(stream, `"name":"get_weather"`) || !strings.Contains(stream, "Paris") || !strings.HasSuffix(stream, "data: [DONE]\n\n") {
				t.Fatal(stream)
			}
			cut := post(true, "required", 5)
			if !strings.Contains(cut, `"finish_reason":"length"`) || strings.Contains(cut, "tool_call") || strings.Contains(cut, "arguments") {
				t.Fatal(cut)
			}
			messages = append(messages, reply, Message{Role: "tool", ToolCallID: call.ID, Content: "Paris: 25 degrees Celsius."})
			answer := post(false, "auto", 80)
			if !strings.Contains(answer, "25") || !strings.Contains(answer, `"finish_reason":"stop"`) {
				t.Fatal(answer)
			}
		})
	}
}

func TestInklingForcedTool(t *testing.T) {
	path := os.Getenv("TINGLY_INKLING")
	if path == "" {
		t.Skip("set TINGLY_INKLING")
	}
	m, err := OpenCPU(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	checkInklingTool(t, m)
}

func TestLlamaInklingTool(t *testing.T) {
	path, lib := os.Getenv("TINGLY_INKLING"), os.Getenv("YZMA_LIB")
	if path == "" || lib == "" {
		t.Skip("set TINGLY_INKLING and YZMA_LIB")
	}
	m, err := Open(path, CPUOptions{Backend: "llama", Library: lib})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.ID() != InklingID || m.ep.window != 512 {
		t.Fatal(m.ID(), m.ep.window)
	}
	checkInklingTool(t, m)
}

func checkInklingTool(t *testing.T, m Backend) {
	t.Helper()
	var defs []Tool
	if err := json.Unmarshal([]byte(weather), &defs); err != nil {
		t.Fatal(err)
	}
	defs[0].Function.Strict = true
	r, err := m.Chat(t.Context(), []Message{{Role: "user", Content: "Call get_weather with city Paris. Use the tool."}}, ChatOptions{Tools: defs, ToolChoice: json.RawMessage(`"required"`), MaxTokens: 48}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("completion=%d calls=%+v", r.CompletionTokens, r.ToolCalls)
	if r.Text != "" || r.FinishReason != "tool_calls" || len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "get_weather" || !strings.Contains(r.ToolCalls[0].Function.Arguments, "Paris") {
		t.Fatal(r)
	}
}
