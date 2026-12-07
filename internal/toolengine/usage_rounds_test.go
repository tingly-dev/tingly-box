package toolengine

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// recordingServerOps keeps what the interceptor reports as the request's usage.
type recordingServerOps struct {
	noopServerOps
	calls int
	usage *protocol.TokenUsage
}

func (r *recordingServerOps) TrackUsage(_ *gin.Context, usage *protocol.TokenUsage) {
	r.calls++
	r.usage = usage
}

// Each round ends the way OpenAI does with stream_options.include_usage: a
// trailing chunk with no choices that carries the round's usage. prompt_tokens
// includes the cache hits; the stored input must not.
func TestStreamInterceptor_OpenAIChatSumsUsageAcrossRounds(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/", nil)

	forwarder := &chunkRoundsForwarder{rounds: [][]openai.ChatCompletionChunk{
		openAIChunks(t,
			`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"`+roundsToolName+`","arguments":"{\"query\":\"go\"}"}}]},"finish_reason":null}]}`,
			`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110,"prompt_tokens_details":{"cached_tokens":60,"cache_write_tokens":30}}}`,
		),
		openAIChunks(t,
			`{"id":"c2","object":"chat.completion.chunk","created":2,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"Done."},"finish_reason":null}]}`,
			`{"id":"c2","object":"chat.completion.chunk","created":2,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`{"id":"c2","object":"chat.completion.chunk","created":2,"model":"m","choices":[],"usage":{"prompt_tokens":150,"completion_tokens":5,"total_tokens":155,"prompt_tokens_details":{"cached_tokens":90}}}`,
		),
	}}
	registry := coretool.NewVirtualToolRegistry()
	registry.Register(coretool.VirtualTool{Name: "advisor"})
	ops := &recordingServerOps{}
	interceptor := NewGenericStreamInterceptor(
		c, ops, &typ.Provider{UUID: "p"}, nil, registry, nil,
		NewOpenAIChatAdapter(), forwarder, cannedExecutor{text: "tool output"},
		InterceptorConfig{MaxRounds: 3},
	)
	if err := interceptor.Run(&openai.ChatCompletionNewParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if forwarder.calls != 2 {
		t.Fatalf("upstream rounds = %d, want 2", forwarder.calls)
	}
	// input = (100-60) + (150-90), read = 60+90, write = 30, output = 10+5.
	if got := ops.usage; ops.calls != 1 || got == nil || got.InputTokens != 100 || got.OutputTokens != 15 ||
		got.CacheReadTokens != 150 || got.CacheWriteTokens != 30 {
		t.Fatalf("tracked %d time(s): %+v, want once with input 100, output 15, read 150, write 30", ops.calls, ops.usage)
	}

	// The client — often another tb recording what it receives — gets one
	// usage chunk for the request, the sum, not one per round.
	var usages []string
	for line := range strings.SplitSeq(rec.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		if u := gjson.Get(data, "usage"); u.Exists() && u.Type != gjson.Null {
			usages = append(usages, u.Raw)
		}
	}
	if len(usages) != 1 {
		t.Fatalf("client got %d usage chunks, want 1:\n%s", len(usages), rec.Body.String())
	}
	u := gjson.Parse(usages[0])
	if u.Get("prompt_tokens").Int() != 250 || u.Get("completion_tokens").Int() != 15 ||
		u.Get("prompt_tokens_details.cached_tokens").Int() != 150 ||
		u.Get("prompt_tokens_details.cache_write_tokens").Int() != 30 {
		t.Fatalf("client usage = %s, want prompt 250, completion 15, cached 150, cache_write 30", usages[0])
	}
	if !strings.HasSuffix(strings.TrimSpace(rec.Body.String()), "data:[DONE]") {
		t.Fatalf("stream does not end with [DONE]:\n%s", rec.Body.String())
	}
}

type completionRoundsForwarder struct {
	rounds []string
	calls  int
}

func (f *completionRoundsForwarder) ForwardStream(context.Context, any, string, any) (StreamHandle, error) {
	return nil, nil
}

func (f *completionRoundsForwarder) ForwardNonStream(context.Context, any, string, any) (any, error) {
	var completion openai.ChatCompletion
	if err := json.Unmarshal([]byte(f.rounds[min(f.calls, len(f.rounds)-1)]), &completion); err != nil {
		return nil, err
	}
	f.calls++
	return &ForwardResult{Message: &completion}, nil
}

func TestLoopProcessor_OpenAIChatSumsUsageAcrossRounds(t *testing.T) {
	forwarder := &completionRoundsForwarder{rounds: []string{
		`{"id":"c1","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"` + roundsToolName + `","arguments":"{\"query\":\"go\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110,"prompt_tokens_details":{"cached_tokens":60,"cache_write_tokens":30}}}`,
		`{"id":"c2","object":"chat.completion","created":2,"model":"m","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"Done."}}],"usage":{"prompt_tokens":150,"completion_tokens":5,"total_tokens":155,"prompt_tokens_details":{"cached_tokens":90},"completion_tokens_details":{"reasoning_tokens":2}}}`,
	}}
	registry := coretool.NewVirtualToolRegistry()
	registry.Register(coretool.VirtualTool{Name: "advisor"})
	processor := NewGenericLoopProcessor(
		context.Background(), noopServerOps{}, &typ.Provider{UUID: "p"}, nil, registry, nil,
		NewOpenAIChatAdapter(), forwarder, cannedExecutor{text: "tool output"},
		InterceptorConfig{MaxRounds: 3},
	)
	if _, err := processor.Run(&openai.ChatCompletionNewParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if forwarder.calls != 2 {
		t.Fatalf("upstream rounds = %d, want 2", forwarder.calls)
	}
	got := processor.Usage()
	if got == nil || got.InputTokens != 100 || got.OutputTokens != 15 ||
		got.CacheReadTokens != 150 || got.CacheWriteTokens != 30 || got.ReasoningTokens != 2 {
		t.Fatalf("Usage() = %+v, want input 100, output 15, read 150, write 30, reasoning 2", got)
	}
}
