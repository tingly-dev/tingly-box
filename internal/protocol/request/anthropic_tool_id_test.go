package request

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
)

func TestAnthropicToolIDsRemainPaired(t *testing.T) {
	ids := []string{"short", strings.Repeat("a", 40), strings.Repeat("x", 40) + "first", strings.Repeat("x", 40) + "second", strings.Repeat("界", 14)}
	input := struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		Messages  []any  `json:"messages"`
	}{Model: "m", MaxTokens: 100}
	var calls, results []any
	for _, id := range ids {
		calls = append(calls, map[string]any{"type": "tool_use", "id": id, "name": "test", "input": map[string]any{}})
	}
	for i := len(ids) - 1; i >= 0; i-- {
		results = append(results, map[string]any{"type": "tool_result", "tool_use_id": ids[i], "content": "ok"})
	}
	input.Messages = []any{map[string]any{"role": "assistant", "content": calls}, map[string]any{"role": "user", "content": results}}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"v1", "beta"} {
		t.Run(variant, func(t *testing.T) {
			var out *openai.ChatCompletionNewParams
			if variant == "v1" {
				var req anthropic.MessageNewParams
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Fatal(err)
				}
				out, _ = ConvertAnthropicToOpenAIRequest(&req, false, false, false)
			} else {
				var req anthropic.BetaMessageNewParams
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Fatal(err)
				}
				out, _ = ConvertAnthropicBetaToOpenAIRequest(&req, false, false, false)
			}
			if len(out.Messages) != len(ids)+1 || out.Messages[0].OfAssistant == nil {
				t.Fatalf("unexpected messages: %+v", out.Messages)
			}
			seen := map[string]bool{}
			for i, call := range out.Messages[0].OfAssistant.ToolCalls {
				id := call.OfFunction.ID
				if id == "" || len(id) > 40 || seen[id] {
					t.Errorf("invalid or duplicate call ID %q", id)
				}
				seen[id] = true
				if i < 2 && id != ids[i] {
					t.Errorf("short ID changed: %q", id)
				}
				if out.Messages[len(ids)-i].OfTool == nil || out.Messages[len(ids)-i].OfTool.ToolCallID != id {
					t.Errorf("call %q has no matching result", id)
				}
			}
			if len(out.Messages[0].OfAssistant.ToolCalls) != len(ids) {
				t.Fatal("missing calls")
			}
		})
	}
}

func TestAnthropicToolIDMappingReservesShortIDs(t *testing.T) {
	long := strings.Repeat("long", 12)
	first := []anthropic.MessageParam{anthropic.NewAssistantMessage(anthropic.NewToolUseBlock(long, map[string]any{}, "test"))}
	short := mapAnthropicToolIDs(first)[long]
	messages := []anthropic.MessageParam{
		anthropic.NewAssistantMessage(anthropic.NewToolUseBlock(long, map[string]any{}, "test"), anthropic.NewToolUseBlock(short, map[string]any{}, "test")),
		anthropic.NewUserMessage(anthropic.NewToolResultBlock(long, "ok", false), anthropic.NewToolResultBlock(short, "ok", false)),
	}
	before, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := ConvertAnthropicToOpenAIRequest(&anthropic.MessageNewParams{Model: "m", MaxTokens: 100, Messages: messages}, false, false, false)
	calls := out.Messages[0].OfAssistant.ToolCalls
	if calls[0].OfFunction.ID == short || calls[1].OfFunction.ID != short {
		t.Fatalf("short ID was not reserved: %+v", calls)
	}
	for i, call := range calls {
		if out.Messages[i+1].OfTool.ToolCallID != call.OfFunction.ID {
			t.Fatal("call and result differ")
		}
	}
	after, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("conversion modified the input messages")
	}
}

func TestAnthropicShortToolIDsRemainPaired(t *testing.T) {
	ids := []string{"toolu_short_a", "toolu_short_b"}
	req := &anthropic.MessageNewParams{
		Model:     "m",
		MaxTokens: 100,
		Messages: []anthropic.MessageParam{
			anthropic.NewAssistantMessage(
				anthropic.NewToolUseBlock(ids[0], map[string]any{}, "first"),
				anthropic.NewToolUseBlock(ids[1], map[string]any{}, "second"),
			),
			anthropic.NewUserMessage(
				anthropic.NewToolResultBlock(ids[0], "first result", false),
				anthropic.NewToolResultBlock(ids[1], "second result", false),
			),
		},
	}

	out, _ := ConvertAnthropicToOpenAIRequest(req, false, false, false)
	if len(out.Messages) != 3 || out.Messages[0].OfAssistant == nil {
		t.Fatalf("unexpected converted messages: %+v", out.Messages)
	}
	calls := out.Messages[0].OfAssistant.ToolCalls
	if len(calls) != len(ids) {
		t.Fatalf("expected %d tool calls, got %d", len(ids), len(calls))
	}
	for i, call := range calls {
		if call.OfFunction == nil || call.OfFunction.ID != ids[i] {
			t.Fatalf("tool call %d ID changed: %+v", i, call)
		}
		if out.Messages[i+1].OfTool == nil || out.Messages[i+1].OfTool.ToolCallID != ids[i] {
			t.Fatalf("tool result %d ID changed: %+v", i, out.Messages[i+1])
		}
	}
}

func TestAnthropicShortToolIDMappingAvoidsAllocation(t *testing.T) {
	messages := []anthropic.MessageParam{
		anthropic.NewAssistantMessage(
			anthropic.NewToolUseBlock("toolu_short_a", map[string]any{}, "first"),
			anthropic.NewToolUseBlock("toolu_short_b", map[string]any{}, "second"),
		),
		anthropic.NewUserMessage(
			anthropic.NewToolResultBlock("toolu_short_a", "first result", false),
			anthropic.NewToolResultBlock("toolu_short_b", "second result", false),
		),
	}

	if got := mapAnthropicToolIDs(messages); got != nil {
		t.Fatalf("short IDs should bypass the mapping table, got %#v", got)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		if mapAnthropicToolIDs(messages) != nil {
			t.Fatal("short IDs should bypass the mapping table")
		}
	}); allocations != 0 {
		t.Fatalf("short-ID mapping allocated %.2f objects per run", allocations)
	}
}

func TestAnthropicToolIDsRoundTripThroughProviderHTTP(t *testing.T) {
	prefix := strings.Repeat("a", maxToolCallIDLength)
	firstID, secondID, shortID := prefix+"_first", prefix+"_second", "toolu_short"
	req := &anthropic.MessageNewParams{
		Model:     "m",
		MaxTokens: 100,
		Messages: []anthropic.MessageParam{
			anthropic.NewAssistantMessage(
				anthropic.NewToolUseBlock(firstID, map[string]any{}, "lookup"),
				anthropic.NewToolUseBlock(secondID, map[string]any{}, "lookup"),
				anthropic.NewToolUseBlock(shortID, map[string]any{}, "lookup"),
			),
			anthropic.NewUserMessage(
				anthropic.NewToolResultBlock(secondID, "second result", false),
				anthropic.NewToolResultBlock(shortID, "short result", false),
				anthropic.NewToolResultBlock(firstID, "first result", false),
			),
		},
	}
	out, _ := ConvertAnthropicToOpenAIRequest(req, false, false, false)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			http.Error(w, "unexpected provider request", http.StatusNotFound)
			return
		}
		var payload struct {
			Messages []struct {
				Role      string `json:"role"`
				ToolCalls []struct {
					ID string `json:"id"`
				} `json:"tool_calls"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(payload.Messages) != 4 || payload.Messages[0].Role != "assistant" || len(payload.Messages[0].ToolCalls) != 3 {
			http.Error(w, "missing tool calls or results", http.StatusBadRequest)
			return
		}
		calls := payload.Messages[0].ToolCalls
		seen := make(map[string]bool, len(calls))
		for _, call := range calls {
			if call.ID == "" || len(call.ID) > maxToolCallIDLength || seen[call.ID] {
				http.Error(w, "invalid or duplicate tool call ID", http.StatusBadRequest)
				return
			}
			seen[call.ID] = true
		}
		if calls[2].ID != shortID {
			http.Error(w, "short tool call ID changed", http.StatusBadRequest)
			return
		}
		for i, callIndex := range []int{1, 2, 0} {
			result := payload.Messages[i+1]
			if result.Role != "tool" || result.ToolCallID != calls[callIndex].ID {
				http.Error(w, "tool call and result IDs are not paired", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"response","choices":[]}`))
	}))
	t.Cleanup(server.Close)

	client := openai.NewClient(
		option.WithBaseURL(server.URL+"/"),
		option.WithUnsafeAllowPlainHTTP(),
		option.WithAPIKey("test"),
		option.WithHTTPClient(server.Client()),
		option.WithMaxRetries(0),
	)
	response, err := client.Chat.Completions.New(t.Context(), *out)
	if err != nil {
		t.Fatal(err)
	}
	if response.ID != "response" {
		t.Fatalf("unexpected provider response ID %q", response.ID)
	}
}

func TestAnthropicToolIDsRemainPairedWithMixedContent(t *testing.T) {
	ids := []string{"toolu_" + strings.Repeat("a", 80), "toolu_" + strings.Repeat("b", 80)}
	req := &anthropic.MessageNewParams{
		Model:     "m",
		MaxTokens: 100,
		Messages: []anthropic.MessageParam{
			anthropic.NewAssistantMessage(
				anthropic.NewTextBlock("before tools"),
				anthropic.NewToolUseBlock(ids[0], map[string]any{"n": 1}, "first"),
				anthropic.NewTextBlock("between tools"),
				anthropic.NewToolUseBlock(ids[1], map[string]any{"n": 2}, "second"),
			),
			anthropic.NewUserMessage(
				anthropic.NewTextBlock("tool outputs:"),
				anthropic.NewToolResultBlock(ids[0], "first result", false),
				anthropic.NewImageBlockBase64("image/png", "iVBORw0KGgo="),
				anthropic.NewToolResultBlock(ids[1], "second result", false),
			),
		},
	}

	out, _ := ConvertAnthropicToOpenAIRequest(req, false, false, false)
	if out.Messages[0].OfAssistant == nil {
		t.Fatalf("assistant tool calls were not preserved: %+v", out.Messages)
	}
	calls := out.Messages[0].OfAssistant.ToolCalls
	if len(calls) != len(ids) {
		t.Fatalf("expected %d tool calls, got %d", len(ids), len(calls))
	}
	for _, call := range calls {
		if len(call.OfFunction.ID) > maxToolCallIDLength {
			t.Fatalf("tool call ID %q exceeds OpenAI limit", call.OfFunction.ID)
		}
	}

	toolMessages := make([]openai.ChatCompletionMessageParamUnion, 0, len(ids))
	for _, message := range out.Messages[1:] {
		if message.OfTool != nil {
			toolMessages = append(toolMessages, message)
		}
	}
	if len(toolMessages) != len(ids) {
		t.Fatalf("expected %d tool messages, got %d", len(ids), len(toolMessages))
	}
	for i, message := range toolMessages {
		if message.OfTool.ToolCallID != calls[i].OfFunction.ID {
			t.Fatalf("tool call %q does not match result %q", calls[i].OfFunction.ID, message.OfTool.ToolCallID)
		}
	}
}
