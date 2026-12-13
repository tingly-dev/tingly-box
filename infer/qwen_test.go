package infer

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestQwen(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" || os.Getenv("YZMA_LIB") == "" {
		t.Skip("set TINGLY_QWEN and YZMA_LIB")
	}
	q, err := LoadQwen(os.Getenv("YZMA_LIB"), path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	r, err := q.Generate(t.Context(), "只回答数字：一加一等于几？", 16)
	t.Logf("%+v", r)
	if err != nil || !strings.Contains(r.Text, "2") {
		t.Fatalf("unexpected answer %+v: %v", r, err)
	}
}

func TestLlamaOptions(t *testing.T) {
	for _, o := range []CPUOptions{{Sessions: 1}, {Quant: "w8a8"}, {Parallel: 2, Batch: true}} {
		if _, err := loadLlama("", QwenID, o); err == nil || !strings.Contains(err.Error(), "GGUF quantization") {
			t.Fatal(err)
		}
	}
}
func TestLlamaTools(t *testing.T) {
	lib := os.Getenv("YZMA_LIB")
	if lib == "" {
		t.Skip("set YZMA_LIB")
	}
	for _, k := range []string{"TINGLY_QWEN", "TINGLY_QWEN3", "TINGLY_QWEN35", "TINGLY_QWEN_Q4"} {
		t.Run(k, func(t *testing.T) {
			path := os.Getenv(k)
			if path == "" {
				t.Skip("set " + k)
			}
			r, err := Open(path, CPUOptions{Backend: "llama", Library: lib})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			var tools []Tool
			if err := json.Unmarshal([]byte(weather), &tools); err != nil {
				t.Fatal(err)
			}
			msgs := []Message{{Role: "user", Content: "Call get_weather with city Paris. Use the tool."}}
			opt := ChatOptions{MaxTokens: 96, Tools: tools, ToolChoice: json.RawMessage(`"required"`)}
			var call ToolCall
			opt.OnToolCall = func(i int, c ToolCall) error { call = c; return nil }
			res, err := r.Chat(t.Context(), msgs, opt, nil)
			if err != nil || res.FinishReason != "tool_calls" || len(res.ToolCalls) != 1 || res.ToolCalls[0] != call || call.Function.Name != "get_weather" || !strings.Contains(call.Function.Arguments, "Paris") {
				t.Fatal(res, err)
			}
			msgs = append(msgs, Message{Role: "assistant", ToolCalls: res.ToolCalls}, Message{Role: "tool", ToolCallID: call.ID, Content: "Paris: 25 degrees Celsius."})
			opt.ToolChoice = nil
			var out strings.Builder
			res, err = r.Chat(t.Context(), msgs, opt, func(s string) error { out.WriteString(s); return nil })
			if err != nil || res.Text != out.String() || !strings.Contains(res.Text, "25") {
				t.Fatal(res, err)
			}
		})
	}
}

func TestLlamaSmol(t *testing.T) {
	path, lib := os.Getenv("TINGLY_SMOL"), os.Getenv("YZMA_LIB")
	if path == "" || lib == "" {
		t.Skip("set TINGLY_SMOL and YZMA_LIB")
	}
	if _, err := checkpointID(path); err == nil {
		t.Fatal("new llama model leaked into GoInfer")
	}
	r, err := Open(path, CPUOptions{Backend: "llama", Library: lib})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.ID() != SmolID {
		t.Fatal(r.ID())
	}
	msgs := []Message{{Role: "user", Content: "What is the capital of France? Answer in one word."}}
	var out strings.Builder
	res, err := r.Chat(t.Context(), msgs, ChatOptions{MaxTokens: 32}, func(s string) error { out.WriteString(s); return nil })
	t.Log(res)
	if err != nil || res.Text != out.String() || !strings.Contains(res.Text, "Paris") {
		t.Fatal(res, err)
	}
	if _, err := r.Chat(t.Context(), msgs, ChatOptions{MaxTokens: 4, Tools: []Tool{{}}}, nil); err == nil {
		t.Fatal("tools accepted")
	}
}
