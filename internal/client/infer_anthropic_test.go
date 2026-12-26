package client

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/require"
	tinfer "github.com/tingly-dev/tingly-infer"

	"github.com/tingly-dev/tingly-box/ai"
	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// fakeInferEngine records the last Chat call and replays scripted results.
type fakeInferEngine struct {
	gotModel string
	gotMsgs  []tinfer.Message
	gotOpt   tinfer.ChatOptions
	// gotEngine is the provider engine the request carried (infersvc.WithEngine).
	gotEngine string

	result tinfer.Result
	err    error
}

func (f *fakeInferEngine) Chat(ctx context.Context, model string, msgs []tinfer.Message, opt tinfer.ChatOptions, emit func(string) error) (tinfer.Result, error) {
	f.gotModel, f.gotMsgs, f.gotOpt = model, msgs, opt
	f.gotEngine = infersvc.EngineFrom(ctx)
	if f.err != nil {
		return tinfer.Result{}, f.err
	}
	if opt.OnBlock != nil {
		for i, b := range f.result.Blocks {
			if err := opt.OnBlock(tinfer.BlockEvent{Kind: tinfer.BlockStart, Index: i, Block: tinfer.Block{Type: b.Type, ID: b.ID, Name: b.Name}}); err != nil {
				return tinfer.Result{}, err
			}
			if b.Type == tinfer.BlockToolUse {
				if err := opt.OnBlock(tinfer.BlockEvent{Kind: tinfer.BlockDelta, Index: i, Block: tinfer.Block{Type: b.Type, Input: b.Input}}); err != nil {
					return tinfer.Result{}, err
				}
			} else {
				delta := b
				if err := opt.OnBlock(tinfer.BlockEvent{Kind: tinfer.BlockDelta, Index: i, Block: delta}); err != nil {
					return tinfer.Result{}, err
				}
			}
			if err := opt.OnBlock(tinfer.BlockEvent{Kind: tinfer.BlockStop, Index: i, Block: tinfer.Block{Type: b.Type}}); err != nil {
				return tinfer.Result{}, err
			}
		}
	}
	return f.result, nil
}
func (f *fakeInferEngine) IDs() []string { return []string{"local-test"} }
func (f *fakeInferEngine) Close() error  { return nil }

func newTestInferClient(engine InferEngine) *inferAnthropicClient {
	p := &typ.Provider{Name: "Infer", APIBase: ai.InferLlamaBase}
	return newInferAnthropicClient(p, "local-test", engine, nil).(*inferAnthropicClient)
}

func decodeBetaParams(t *testing.T, raw string) *anthropic.BetaMessageNewParams {
	t.Helper()
	var req anthropic.BetaMessageNewParams
	require.NoError(t, json.Unmarshal([]byte(raw), &req))
	protocol.RestoreSamplingExtras(&req, []byte(raw))
	return &req
}

func TestInferAnthropicMapsBlocksToolsAndOptions(t *testing.T) {
	engine := &fakeInferEngine{result: tinfer.Result{
		Blocks:           []tinfer.Block{{Type: tinfer.BlockText, Text: "ok"}},
		Text:             "ok",
		StopReason:       tinfer.StopEndTurn,
		PromptTokens:     12,
		CompletionTokens: 3,
	}}
	c := newTestInferClient(engine)
	req := decodeBetaParams(t, `{
		"model": "local-test",
		"max_tokens": 64,
		"temperature": 0.5,
		"top_p": 0.9,
		"top_k": 20,
		"stop_sequences": ["END"],
		"system": [{"type":"text","text":"You are brief.","cache_control":{"type":"ephemeral","ttl":"1h"}}],
		"tools": [{"name":"get_weather","description":"weather","input_schema":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}],
		"tool_choice": {"type":"tool","name":"get_weather","disable_parallel_tool_use":true},
		"thinking": {"type":"enabled","budget_tokens":16},
		"messages": [
			{"role":"user","content":"Weather in Paris?"},
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"get_weather","input":{"city":"Paris"}},{"type":"text","text":"checking"}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":[{"type":"text","text":"18C"}]},{"type":"text","text":"Now answer."}]}
		]
	}`)

	msg, err := c.BetaMessagesNew(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "local-test", engine.gotModel)
	require.Equal(t, 64, engine.gotOpt.MaxTokens)
	require.Equal(t, 0.5, engine.gotOpt.Temperature)
	require.Equal(t, 0.9, engine.gotOpt.TopP)
	require.Equal(t, 20, engine.gotOpt.TopK)
	require.Equal(t, []string{"END"}, engine.gotOpt.Stop)
	require.True(t, engine.gotOpt.EnableThinking)
	require.Equal(t, 16, engine.gotOpt.ThinkingBudget)
	require.NotNil(t, engine.gotOpt.ParallelToolCalls)
	require.False(t, *engine.gotOpt.ParallelToolCalls)
	require.Len(t, engine.gotOpt.SystemBlocks, 1)
	require.Equal(t, "You are brief.", engine.gotOpt.SystemBlocks[0].Text)
	require.NotNil(t, engine.gotOpt.SystemBlocks[0].CacheControl)
	require.Equal(t, "1h", engine.gotOpt.SystemBlocks[0].CacheControl.TTL)
	require.Len(t, engine.gotOpt.Tools, 1)
	require.Equal(t, "get_weather", engine.gotOpt.Tools[0].Function.Name)
	require.JSONEq(t, `{"type":"function","function":{"name":"get_weather"}}`, string(engine.gotOpt.ToolChoice))

	require.Len(t, engine.gotMsgs, 3)
	require.Equal(t, "user", engine.gotMsgs[0].Role)
	require.Equal(t, "Weather in Paris?", engine.gotMsgs[0].Blocks[0].Text)
	require.Len(t, engine.gotMsgs[1].Blocks, 2)
	require.Equal(t, tinfer.BlockToolUse, engine.gotMsgs[1].Blocks[0].Type)
	require.Equal(t, "get_weather", engine.gotMsgs[1].Blocks[0].Name)
	require.JSONEq(t, `{"city":"Paris"}`, string(engine.gotMsgs[1].Blocks[0].Input))
	require.Equal(t, tinfer.BlockToolResult, engine.gotMsgs[2].Blocks[0].Type)
	require.Equal(t, "call_1", engine.gotMsgs[2].Blocks[0].ToolUseID)
	require.Len(t, engine.gotMsgs[2].Blocks[0].Content, 1)
	require.Equal(t, "18C", engine.gotMsgs[2].Blocks[0].Content[0].Text)
	require.Equal(t, "Now answer.", engine.gotMsgs[2].Blocks[1].Text)

	require.Equal(t, "ok", msg.Content[0].Text)
	require.Equal(t, "end_turn", string(msg.StopReason))
	require.EqualValues(t, 12, msg.Usage.InputTokens)
	require.EqualValues(t, 3, msg.Usage.OutputTokens)
}

func TestInferAnthropicStreamsBlockEventsAndUsage(t *testing.T) {
	engine := &fakeInferEngine{result: tinfer.Result{
		Blocks: []tinfer.Block{
			{Type: tinfer.BlockThinking, Thinking: "hmm"},
			{Type: tinfer.BlockText, Text: "hello"},
			{Type: tinfer.BlockToolUse, ID: "call_2", Name: "get_weather", Input: json.RawMessage(`{"city":"Paris"}`)},
		},
		StopReason:       tinfer.StopToolUse,
		PromptTokens:     20,
		CompletionTokens: 7,
		CachedTokens:     5,
		CacheWriteTokens: 4,
	}}
	c := newTestInferClient(engine)
	req := decodeBetaParams(t, `{"model":"local-test","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`)
	stream := c.BetaMessagesNewStreaming(t.Context(), req)
	defer stream.Close()

	var types []string
	var text, thinking, toolJSON string
	var inputTokens, outputTokens, readTokens, writeTokens int64
	for stream.Next() {
		ev := stream.Current()
		var wire struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Delta struct {
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Usage struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		}
		require.NoError(t, json.Unmarshal([]byte(ev.RawJSON()), &wire))
		types = append(types, wire.Type)
		switch wire.Type {
		case "content_block_delta":
			text += wire.Delta.Text
			thinking += wire.Delta.Thinking
			toolJSON += wire.Delta.PartialJSON
		case "message_delta":
			inputTokens = wire.Usage.InputTokens
			outputTokens = wire.Usage.OutputTokens
			readTokens = wire.Usage.CacheReadInputTokens
			writeTokens = wire.Usage.CacheCreationInputTokens
		}
	}
	require.NoError(t, stream.Err())
	require.Equal(t, surround, types)
	require.Equal(t, "hello", text)
	require.Equal(t, "hmm", thinking)
	require.JSONEq(t, `{"city":"Paris"}`, toolJSON)
	// tinfer.Usage(): input = prompt - read - write = 20 - 5 - 4 = 11.
	require.EqualValues(t, 11, inputTokens)
	require.EqualValues(t, 7, outputTokens)
	require.EqualValues(t, 5, readTokens)
	require.EqualValues(t, 4, writeTokens)
}

var surround = []string{
	"message_start",
	"content_block_start", "content_block_delta", "content_block_stop",
	"content_block_start", "content_block_delta", "content_block_stop",
	"content_block_start", "content_block_delta", "content_block_stop",
	"message_delta",
	"message_stop",
}

func TestInferAnthropicMapsErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{tinfer.ErrBusy, 429},
		{tinfer.ErrWorker, 429},
		{tinfer.ErrClosed, 503},
		{tinfer.ErrContextOverflow, 400},
		{tinfer.ErrUnsupported, 400},
	}
	for _, tc := range cases {
		c := newTestInferClient(&fakeInferEngine{err: tc.err})
		req := decodeBetaParams(t, `{"model":"local-test","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`)
		_, err := c.BetaMessagesNew(t.Context(), req)
		require.Error(t, err)
		require.ErrorIs(t, err, tc.err)
		var status *protocol.HTTPStatusError
		require.True(t, errors.As(err, &status), "err=%v", err)
		require.Equal(t, tc.status, status.Status)
	}
}

func TestInferAnthropicServesV1Wire(t *testing.T) {
	engine := &fakeInferEngine{result: tinfer.Result{
		Blocks:           []tinfer.Block{{Type: tinfer.BlockText, Text: "one"}},
		StopReason:       tinfer.StopEndTurn,
		PromptTokens:     3,
		CompletionTokens: 1,
	}}
	c := newTestInferClient(engine)
	var v1 anthropic.MessageNewParams
	require.NoError(t, json.Unmarshal([]byte(`{"model":"local-test","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`), &v1))

	msg, err := c.MessagesNew(t.Context(), &v1)
	require.NoError(t, err)
	require.Equal(t, "one", msg.Content[0].Text)
	require.Equal(t, "local-test", string(msg.Model))

	engine.result = tinfer.Result{Blocks: []tinfer.Block{{Type: tinfer.BlockText, Text: "one"}}, StopReason: tinfer.StopEndTurn, PromptTokens: 3, CompletionTokens: 1}
	stream := c.MessagesNewStreaming(t.Context(), &v1)
	defer stream.Close()
	var text string
	var sawStop bool
	for stream.Next() {
		ev := stream.Current()
		switch string(ev.Type) {
		case "content_block_delta":
			text += ev.Delta.Text
		case "message_stop":
			sawStop = true
		}
	}
	require.NoError(t, stream.Err())
	require.Equal(t, "one", text)
	require.True(t, sawStop)
}

// The provider's engine travels with the request, so a custom model name on
// tingly-infer-mlx is looked up as an MLX folder.
func TestInferAnthropicPassesTheProviderEngine(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{ai.InferLlamaBase, ai.InferEngineLlama},
		{ai.InferMLXBase, ai.InferEngineMLX},
		{"infer://local", ai.InferEngineLlama},
	} {
		engine := &fakeInferEngine{result: tinfer.Result{Text: "ok", Blocks: []tinfer.Block{{Type: tinfer.BlockText, Text: "ok"}}, StopReason: tinfer.StopEndTurn}}
		c := newInferAnthropicClient(&typ.Provider{Name: "Infer", APIBase: tc.base}, "m", engine, nil).(*inferAnthropicClient)
		_, err := c.BetaMessagesNew(context.Background(), decodeBetaParams(t, `{"model":"m","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`))
		require.NoError(t, err)
		require.Equal(t, tc.want, engine.gotEngine, tc.base)
	}
}
