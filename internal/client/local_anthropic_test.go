package client

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-infer"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// fakeLocalEngine records the last Chat call and replays scripted results.
type fakeLocalEngine struct {
	gotModel string
	gotMsgs  []infer.Message
	gotOpt   infer.ChatOptions

	result infer.Result
	err    error
}

func (f *fakeLocalEngine) Chat(ctx context.Context, model string, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
	f.gotModel, f.gotMsgs, f.gotOpt = model, msgs, opt
	if f.err != nil {
		return infer.Result{}, f.err
	}
	if opt.OnBlock != nil {
		for i, b := range f.result.Blocks {
			if err := opt.OnBlock(infer.BlockEvent{Kind: infer.BlockStart, Index: i, Block: infer.Block{Type: b.Type, ID: b.ID, Name: b.Name}}); err != nil {
				return infer.Result{}, err
			}
			if b.Type == infer.BlockToolUse {
				if err := opt.OnBlock(infer.BlockEvent{Kind: infer.BlockDelta, Index: i, Block: infer.Block{Type: b.Type, Input: b.Input}}); err != nil {
					return infer.Result{}, err
				}
			} else {
				delta := b
				if err := opt.OnBlock(infer.BlockEvent{Kind: infer.BlockDelta, Index: i, Block: delta}); err != nil {
					return infer.Result{}, err
				}
			}
			if err := opt.OnBlock(infer.BlockEvent{Kind: infer.BlockStop, Index: i, Block: infer.Block{Type: b.Type}}); err != nil {
				return infer.Result{}, err
			}
		}
	}
	return f.result, nil
}
func (f *fakeLocalEngine) IDs() []string { return []string{"local-test"} }
func (f *fakeLocalEngine) Close() error  { return nil }

func newTestLocalClient(engine LocalEngine) *localAnthropicClient {
	p := &typ.Provider{Name: "Local", APIBase: typ.NativeInferBase}
	return newLocalAnthropicClient(p, "local-test", engine, nil).(*localAnthropicClient)
}

func decodeBetaParams(t *testing.T, raw string) *anthropic.BetaMessageNewParams {
	t.Helper()
	var req anthropic.BetaMessageNewParams
	require.NoError(t, json.Unmarshal([]byte(raw), &req))
	protocol.RestoreSamplingExtras(&req, []byte(raw))
	return &req
}

func TestLocalAnthropicMapsBlocksToolsAndOptions(t *testing.T) {
	engine := &fakeLocalEngine{result: infer.Result{
		Blocks:           []infer.Block{{Type: infer.BlockText, Text: "ok"}},
		Text:             "ok",
		StopReason:       infer.StopEndTurn,
		PromptTokens:     12,
		CompletionTokens: 3,
	}}
	c := newTestLocalClient(engine)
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
	require.Equal(t, infer.BlockToolUse, engine.gotMsgs[1].Blocks[0].Type)
	require.Equal(t, "get_weather", engine.gotMsgs[1].Blocks[0].Name)
	require.JSONEq(t, `{"city":"Paris"}`, string(engine.gotMsgs[1].Blocks[0].Input))
	require.Equal(t, infer.BlockToolResult, engine.gotMsgs[2].Blocks[0].Type)
	require.Equal(t, "call_1", engine.gotMsgs[2].Blocks[0].ToolUseID)
	require.Len(t, engine.gotMsgs[2].Blocks[0].Content, 1)
	require.Equal(t, "18C", engine.gotMsgs[2].Blocks[0].Content[0].Text)
	require.Equal(t, "Now answer.", engine.gotMsgs[2].Blocks[1].Text)

	require.Equal(t, "ok", msg.Content[0].Text)
	require.Equal(t, "end_turn", string(msg.StopReason))
	require.EqualValues(t, 12, msg.Usage.InputTokens)
	require.EqualValues(t, 3, msg.Usage.OutputTokens)
}

func TestLocalAnthropicStreamsBlockEventsAndUsage(t *testing.T) {
	engine := &fakeLocalEngine{result: infer.Result{
		Blocks: []infer.Block{
			{Type: infer.BlockThinking, Thinking: "hmm"},
			{Type: infer.BlockText, Text: "hello"},
			{Type: infer.BlockToolUse, ID: "call_2", Name: "get_weather", Input: json.RawMessage(`{"city":"Paris"}`)},
		},
		StopReason:       infer.StopToolUse,
		PromptTokens:     20,
		CompletionTokens: 7,
		CachedTokens:     5,
		CacheWriteTokens: 4,
	}}
	c := newTestLocalClient(engine)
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
	// infer.Usage(): input = prompt - read - write = 20 - 5 - 4 = 11.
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

func TestLocalAnthropicMapsErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{infer.ErrBusy, 429},
		{infer.ErrWorker, 429},
		{infer.ErrClosed, 503},
		{infer.ErrContextOverflow, 400},
		{infer.ErrUnsupported, 400},
	}
	for _, tc := range cases {
		c := newTestLocalClient(&fakeLocalEngine{err: tc.err})
		req := decodeBetaParams(t, `{"model":"local-test","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`)
		_, err := c.BetaMessagesNew(t.Context(), req)
		require.Error(t, err)
		require.ErrorIs(t, err, tc.err)
		var status *protocol.HTTPStatusError
		require.True(t, errors.As(err, &status), "err=%v", err)
		require.Equal(t, tc.status, status.Status)
	}
}

func TestLocalAnthropicServesV1Wire(t *testing.T) {
	engine := &fakeLocalEngine{result: infer.Result{
		Blocks:           []infer.Block{{Type: infer.BlockText, Text: "one"}},
		StopReason:       infer.StopEndTurn,
		PromptTokens:     3,
		CompletionTokens: 1,
	}}
	c := newTestLocalClient(engine)
	var v1 anthropic.MessageNewParams
	require.NoError(t, json.Unmarshal([]byte(`{"model":"local-test","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`), &v1))

	msg, err := c.MessagesNew(t.Context(), &v1)
	require.NoError(t, err)
	require.Equal(t, "one", msg.Content[0].Text)
	require.Equal(t, "local-test", string(msg.Model))

	engine.result = infer.Result{Blocks: []infer.Block{{Type: infer.BlockText, Text: "one"}}, StopReason: infer.StopEndTurn, PromptTokens: 3, CompletionTokens: 1}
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
