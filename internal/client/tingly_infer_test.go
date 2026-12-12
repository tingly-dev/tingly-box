package client

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestTinglyInferChat runs against the local CPU worker started as in infer/README.md.
func TestTinglyInferChat(t *testing.T) {
	if os.Getenv("TINGLY_INFER_LIVE") != "1" {
		t.Skip("requires local tingly-infer Qwen CPU worker")
	}
	const model = "qwen2.5-0.5b-instruct"
	c, err := NewOpenAIClient(&typ.Provider{UUID: "infer-smoke", APIBase: "http://127.0.0.1:18191/v1"}, model, typ.SessionID{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	req := openai.ChatCompletionNewParams{Model: model, MaxTokens: openai.Int(12), Messages: []openai.ChatCompletionMessageParamUnion{
		openai.SystemMessage("你是助手。"), openai.UserMessage("我的名字是小明。"), openai.AssistantMessage("你好，小明。"), openai.UserMessage("我的名字是什么？只回答名字。"),
	}}
	full, err := c.ChatCompletionsNew(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Choices) != 1 || !strings.Contains(full.Choices[0].Message.Content, "小明") {
		t.Fatalf("unexpected reply: %+v", full.Choices)
	}
	req.StreamOptions = openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)}
	stream := c.ChatCompletionsNewStreaming(ctx, req)
	defer stream.Close()
	var text strings.Builder
	var total int64
	var finish string
	for stream.Next() {
		chunk := stream.Current()
		if len(chunk.Choices) == 0 {
			total = chunk.Usage.TotalTokens
			continue
		}
		choice := chunk.Choices[0]
		text.WriteString(choice.Delta.Content)
		if choice.FinishReason != "" {
			finish = choice.FinishReason
		}
	}
	if err := stream.Err(); err != nil {
		t.Fatal(err)
	}
	if text.String() != full.Choices[0].Message.Content || finish != "stop" || total == 0 || total != full.Usage.TotalTokens {
		t.Fatalf("stream %q finish=%q total=%d, full %q total=%d", text.String(), finish, total, full.Choices[0].Message.Content, full.Usage.TotalTokens)
	}
}
