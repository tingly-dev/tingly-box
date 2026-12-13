//go:build infer

package client

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/infer"
	"github.com/tingly-dev/tingly-box/internal/nativecache"
)

type fakeNative struct {
	infer.Backend
	generate func(context.Context, []infer.Message, infer.ChatOptions, func(string) error) (infer.Result, error)
}

func (fakeNative) ID() string { return "local" }
func (f fakeNative) Chat(ctx context.Context, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
	return f.generate(ctx, msgs, opt, emit)
}

func TestNativeStream(t *testing.T) {
	bound := nativecache.Bind(t.Context(), "local", "secret")
	req := openai.ChatCompletionNewParams{Model: "local", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hello")}, MaxTokens: openai.Int(7)}
	c := nativeClient{engine: fakeNative{generate: func(ctx context.Context, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
		if len(msgs) != 1 || msgs[0].Content != "hello" || opt.MaxTokens != 7 || opt.Prefix.Scope != nativecache.Scope(bound) {
			return infer.Result{}, errors.New("bad input")
		}
		if emit != nil {
			if err := emit("hi"); err != nil {
				return infer.Result{}, err
			}
		}
		return infer.Result{Text: "hi", FinishReason: "stop", PromptTokens: 2, CompletionTokens: 1, CachedTokens: 1, CacheWriteTokens: 1}, nil
	}}}
	resp, err := c.ChatCompletionsNew(bound, req)
	if err != nil || resp.Choices[0].Message.Content != "hi" || resp.Usage.PromptTokensDetails.CachedTokens != 1 || resp.Usage.PromptTokensDetails.CacheWriteTokens != 1 {
		t.Fatal(resp, err)
	}
	stream := c.ChatCompletionsNewStreaming(bound, req)
	defer stream.Close()
	if !stream.Next() || stream.Current().Choices[0].Delta.Content != "hi" {
		t.Fatal(stream.Err())
	}
	if !stream.Next() || stream.Current().Choices[0].FinishReason != "stop" {
		t.Fatal(stream.Err())
	}
	if !stream.Next() || stream.Current().Usage.TotalTokens != 3 || stream.Current().Usage.PromptTokensDetails.CachedTokens != 1 || stream.Current().Usage.PromptTokensDetails.CacheWriteTokens != 1 || stream.Next() || stream.Err() != nil {
		t.Fatal(stream.Err())
	}
	req.Model = "remote"
	if _, err := c.ChatCompletionsNew(t.Context(), req); err == nil {
		t.Fatal("wrong model accepted")
	}
}

func TestNativeStreamCancel(t *testing.T) {
	done := make(chan struct{})
	c := nativeClient{engine: fakeNative{generate: func(ctx context.Context, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
		defer close(done)
		if err := emit("first"); err != nil {
			return infer.Result{}, err
		}
		return infer.Result{}, emit("blocked")
	}}}
	stream := c.ChatCompletionsNewStreaming(t.Context(), openai.ChatCompletionNewParams{Model: "local", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hello")}})
	if !stream.Next() {
		t.Fatal(stream.Err())
	}
	stream.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("producer still blocked")
	}
}

func TestNativeStreamError(t *testing.T) {
	sentinel := errors.New("decode failed")
	c := nativeClient{engine: fakeNative{generate: func(ctx context.Context, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
		if err := emit("partial"); err != nil {
			return infer.Result{}, err
		}
		return infer.Result{}, sentinel
	}}}
	stream := c.ChatCompletionsNewStreaming(t.Context(), openai.ChatCompletionNewParams{Model: "local", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hello")}})
	defer stream.Close()
	if !stream.Next() || stream.Next() || !errors.Is(stream.Err(), sentinel) {
		t.Fatal(stream.Err())
	}
}

func TestNativeGPUConfig(t *testing.T) {
	t.Setenv("TINGLY_INFER_MODEL", "unused.gguf")
	t.Setenv("TINGLY_INFER_LIB", "")
	t.Setenv("TINGLY_INFER_GPU_LAYERS", "abc")
	if _, err := openNative(); err == nil || !strings.Contains(err.Error(), "integer") {
		t.Fatal(err)
	}
	t.Setenv("TINGLY_INFER_GPU_LAYERS", "-1")
	if _, err := openNative(); err == nil || !strings.Contains(err.Error(), "TINGLY_INFER_LIB") {
		t.Fatal(err)
	}
}

func TestNativePolicyConfiguration(t *testing.T) {
	t.Setenv("TINGLY_INFER_MODEL", "unused.gguf")
	t.Setenv("TINGLY_INFER_MAX_OUTPUT_TOKENS", "-1")
	if _, err := openNative(); err == nil || !strings.Contains(err.Error(), "MAX_OUTPUT_TOKENS") {
		t.Fatal(err)
	}
	t.Setenv("TINGLY_INFER_MAX_OUTPUT_TOKENS", "64")
	t.Setenv("TINGLY_INFER_DISABLE_TOOLS", "maybe")
	if _, err := openNative(); err == nil || !strings.Contains(err.Error(), "DISABLE_TOOLS") {
		t.Fatal(err)
	}
}

func TestNativeResourceConfiguration(t *testing.T) {
	t.Setenv("TINGLY_INFER_MODEL", "unused.gguf")
	for name, value := range map[string]string{"TINGLY_INFER_PARALLEL": "5", "TINGLY_INFER_BATCH": "maybe", "TINGLY_INFER_VRAM_MIB": "-1"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := openNative(); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatal(err)
			}
		})
	}
}
