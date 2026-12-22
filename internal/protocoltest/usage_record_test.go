package protocoltest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// The usage a request is billed with, read back from the gateway's usage
// store: what the dashboard and the quota limits see. Each case's provider
// reports cache reads (and writes where it can), so a path that drops or
// double counts any part of usage shows up as a mismatch with the provider's
// numbers.

type wantUsage struct {
	input, output, cacheRead, cacheWrite int
}

// storedUsage waits for the one usage record the request wrote.
func storedUsage(t *testing.T, env *TestEnv) db.UsageRecord {
	t.Helper()
	store := env.gateway.UsageStore()
	deadline := time.Now().Add(5 * time.Second)
	for {
		records, _, err := store.GetRecords(time.Now().Add(-time.Hour), time.Now().Add(time.Hour), nil, 10, 0)
		if err != nil {
			t.Fatalf("read usage records: %v", err)
		}
		if len(records) > 1 {
			t.Fatalf("got %d usage records, want 1: %+v", len(records), records)
		}
		if len(records) == 1 {
			return records[0]
		}
		if time.Now().After(deadline) {
			t.Fatal("no usage record was written")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func checkStoredUsage(t *testing.T, env *TestEnv, want wantUsage) {
	t.Helper()
	got := storedUsage(t, env)
	if got.InputTokens != want.input || got.OutputTokens != want.output ||
		got.CacheReadTokens != want.cacheRead || got.CacheWriteTokens != want.cacheWrite {
		t.Fatalf("stored usage input=%d output=%d cache_read=%d cache_write=%d, want input=%d output=%d cache_read=%d cache_write=%d",
			got.InputTokens, got.OutputTokens, got.CacheReadTokens, got.CacheWriteTokens,
			want.input, want.output, want.cacheRead, want.cacheWrite)
	}
}

// ─── Google target ───────────────────────────────────────────────────────────

const googleCachedUsageScenarioName = "google_cached_usage"

// Gemini's promptTokenCount (1000) includes the 800 cached tokens, and
// thoughtsTokenCount (20) is billed as output beside candidatesTokenCount (50).
func googleCachedUsageScenario() Scenario {
	body := map[string]any{
		"candidates": []map[string]any{{
			"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": "Paris."}}},
			"finishReason": "STOP",
			"index":        0,
		}},
		"usageMetadata": map[string]any{
			"promptTokenCount":        1000,
			"cachedContentTokenCount": 800,
			"candidatesTokenCount":    50,
			"thoughtsTokenCount":      20,
			"totalTokenCount":         1070,
		},
	}
	return Scenario{
		Name: googleCachedUsageScenarioName,
		MockResponses: map[ResponseFormat]MockResponseBuilder{
			FormatGoogle: {
				NonStream: func() (int, []byte) { return http.StatusOK, mustMarshal(body) },
				Stream:    func() []string { return []string{"data: " + string(mustMarshal(body))} },
			},
		},
	}
}

func TestStoredUsage_GoogleTargetCountsCacheOnce(t *testing.T) {
	t.Parallel()
	for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, protocol.TypeOpenAIChat} {
		for _, streaming := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", source, streaming), func(t *testing.T) {
				t.Parallel()
				env := NewTestEnv(t)
				path, body, _ := routedRequest(env, source, protocol.TypeGoogle, googleCachedUsageScenario(), streaming)
				if status, raw := sendRaw(t, env, path, body); status != http.StatusOK {
					t.Fatalf("status = %d: %s", status, raw)
				}
				checkStoredUsage(t, env, wantUsage{input: 200, output: 70, cacheRead: 800})
			})
		}
	}
}

// ─── Server-owned tool loop ──────────────────────────────────────────────────

const toolLoopUsageScenarioName = "tool_loop_cached_usage"

// toolLoopUsageScenario is OwnedToolScenario with cache usage on both rounds:
// round 1 (the server tool call) reads 60 and writes 30 cached tokens, round 2
// (the answer) reads 90.
func toolLoopUsageScenario() Scenario {
	pick := func(request []byte, first, final []string) []string {
		if callsOwnedTool(request) {
			return first
		}
		return final
	}
	chatFirst := matrixChatOwnedTool()
	chatFirst["usage"] = map[string]any{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110,
		"prompt_tokens_details": map[string]any{"cached_tokens": 60, "cache_write_tokens": 30}}
	chatFinal := matrixChatOwnedToolFinal()
	chatFinal["usage"] = map[string]any{"prompt_tokens": 150, "completion_tokens": 5, "total_tokens": 155,
		"prompt_tokens_details": map[string]any{"cached_tokens": 90}}
	chatFirstStream := withChatUsageChunk(matrixChatOwnedToolStream(), `"chatcmpl-owned-tool"`, chatFirst["usage"])
	chatFinalStream := withChatUsageChunk(matrixChatOwnedToolFinalStream(), `"chatcmpl-owned-tool-final"`, chatFinal["usage"])

	// Anthropic: input_tokens is the uncached part only; reads and writes sit
	// beside it.
	anthropicFirst := matrixAnthropicOwnedTool()
	anthropicFirst["usage"] = map[string]any{"input_tokens": 10, "output_tokens": 10,
		"cache_read_input_tokens": 60, "cache_creation_input_tokens": 30}
	anthropicFinal := matrixAnthropicOwnedToolFinal()
	anthropicFinal["usage"] = map[string]any{"input_tokens": 60, "output_tokens": 5, "cache_read_input_tokens": 90}
	anthropicFirstStream := []string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg-owned-tool","type":"message","role":"assistant","model":"worker-model","content":[],"stop_reason":null,"usage":{"input_tokens":10,"output_tokens":0,"cache_read_input_tokens":60,"cache_creation_input_tokens":30}}}`,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu-owned-tool","name":"tingly_box_mcp__builtin__echo","input":{}}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"q\":\"x\"}"}}`,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":10}}`,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
	}
	anthropicFinalStream := []string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg-owned-tool-final","type":"message","role":"assistant","model":"worker-model","content":[],"stop_reason":null,"usage":{"input_tokens":60,"output_tokens":0,"cache_read_input_tokens":90}}}`,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"owned-tool-final"}}`,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":5}}`,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
	}

	return Scenario{
		Name: toolLoopUsageScenarioName,
		MockResponses: map[ResponseFormat]MockResponseBuilder{
			FormatOpenAIChat: {
				NonStreamFor: func(request []byte) (int, []byte) {
					if callsOwnedTool(request) {
						return http.StatusOK, mustMarshal(chatFirst)
					}
					return http.StatusOK, mustMarshal(chatFinal)
				},
				StreamFor: func(request []byte) []string { return pick(request, chatFirstStream, chatFinalStream) },
			},
			FormatAnthropic: {
				NonStreamFor: func(request []byte) (int, []byte) {
					if callsOwnedTool(request) {
						return http.StatusOK, mustMarshal(anthropicFirst)
					}
					return http.StatusOK, mustMarshal(anthropicFinal)
				},
				StreamFor: func(request []byte) []string { return pick(request, anthropicFirstStream, anthropicFinalStream) },
			},
		},
	}
}

// withChatUsageChunk inserts the trailing usage-only chunk OpenAI sends with
// stream_options.include_usage before [DONE].
func withChatUsageChunk(stream []string, id string, usage any) []string {
	chunk := `data: {"id":` + id + `,"object":"chat.completion.chunk","created":1,"model":"worker-model","choices":[],"usage":` + string(mustMarshal(usage)) + `}`
	out := append([]string{}, stream[:len(stream)-1]...)
	return append(out, chunk, stream[len(stream)-1])
}

// Both rounds of a server tool loop are billed to the request: input
// (100-60)+(150-90) = 100, output 15, cache read 150, cache write 30.
func TestStoredUsage_ToolLoopSumsRoundsWithCache(t *testing.T) {
	t.Parallel()
	for _, pair := range []ProtocolPair{
		{Source: protocol.TypeOpenAIChat, Target: protocol.TypeOpenAIChat},
		{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeAnthropicBeta},
	} {
		for _, streaming := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-to-%s/stream=%v", pair.Source, pair.Target, streaming), func(t *testing.T) {
				t.Parallel()
				echo := NewEchoServertoolProvider()
				env := NewTestEnv(t, NewTestEnvOptionWithServertoolProviders(echo))
				path, body, _ := routedRequest(env, pair.Source, pair.Target, toolLoopUsageScenario(), streaming)
				status, raw := sendRaw(t, env, path, body)
				if status != http.StatusOK {
					t.Fatalf("status = %d: %s", status, raw)
				}
				if got := env.VirtualCallCount(); got != 2 {
					t.Fatalf("upstream calls = %d, want 2 (tool round + final round)", got)
				}
				checkStoredUsage(t, env, wantUsage{input: 100, output: 15, cacheRead: 150, cacheWrite: 30})
			})
		}
	}
}
