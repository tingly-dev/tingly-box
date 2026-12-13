//go:build infer

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/tingly-dev/tingly-box/infer"
	"github.com/tingly-dev/tingly-box/infer/profile"
	"github.com/tingly-dev/tingly-box/internal/nativecache"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The server owns one runtime. Per-request clients never close shared weights.
type nativeSlot struct{ active atomic.Pointer[infer.Runtime] }

func openNative() (*infer.Runtime, error) {
	path := os.Getenv("TINGLY_INFER_MODEL")
	if path == "" {
		return nil, errors.New("set TINGLY_INFER_MODEL to a trusted GGUF file")
	}
	opts := infer.CPUOptions{Library: os.Getenv("TINGLY_INFER_LIB"), Queue: 4}
	if raw := os.Getenv("TINGLY_INFER_PREFIX_SLOTS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 8 {
			return nil, errors.New("TINGLY_INFER_PREFIX_SLOTS must be 0..8")
		}
		opts.PrefixSlots = n
	}
	if raw := os.Getenv("TINGLY_INFER_MAX_OUTPUT_TOKENS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, errors.New("TINGLY_INFER_MAX_OUTPUT_TOKENS must be a nonnegative integer")
		}
		opts.Policy.MaxOutputTokens = n
	}
	if raw := os.Getenv("TINGLY_INFER_PARALLEL"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 4 {
			return nil, errors.New("TINGLY_INFER_PARALLEL must be 1..4")
		}
		opts.Parallel = n
	}
	for name, dst := range map[string]*bool{"TINGLY_INFER_BATCH": &opts.Batch, "TINGLY_INFER_DISABLE_TOOLS": &opts.Policy.DisableTools, "TINGLY_INFER_DISABLE_THINKING": &opts.Policy.DisableThinking} {
		if raw := os.Getenv(name); raw != "" {
			v, err := strconv.ParseBool(raw)
			if err != nil {
				return nil, fmt.Errorf("%s must be boolean", name)
			}
			*dst = v
		}
	}
	if raw, cost := os.Getenv("TINGLY_INFER_VRAM_MIB"), os.Getenv("TINGLY_INFER_VRAM_CONTEXT_MIB"); raw != "" || cost != "" {
		limit, e1 := strconv.ParseUint(raw, 10, 64)
		estimate, e2 := strconv.ParseUint(cost, 10, 64)
		if e1 != nil || e2 != nil {
			return nil, errors.New("set both TINGLY_INFER_VRAM_MIB and TINGLY_INFER_VRAM_CONTEXT_MIB to positive integers")
		}
		b, err := infer.NewVRAMBudget(limit, estimate)
		if err != nil {
			return nil, err
		}
		opts.VRAM = b
	}
	opts.GPUDevice = os.Getenv("TINGLY_INFER_GPU_DEVICE")
	if raw := os.Getenv("TINGLY_INFER_GPU_LAYERS"); raw != "" {
		layers, err := strconv.Atoi(raw)
		if err != nil {
			return nil, errors.New("TINGLY_INFER_GPU_LAYERS must be an integer")
		}
		opts.GPULayers = layers
	}
	if target := os.Getenv("TINGLY_INFER_PROFILE"); target != "" {
		switch target {
		case "cpu", "metal", "amd", "cuda":
		default:
			return nil, errors.New("invalid TINGLY_INFER_PROFILE")
		}
		if target != "cpu" && os.Getenv("TINGLY_INFER_GPU_LAYERS") == "" {
			opts.GPULayers = -1
		}
		lib, err := profile.Library(target, opts.Library, opts.GPULayers != 0)
		if err != nil {
			return nil, err
		}
		opts.Library = lib
		if target != "cpu" && opts.GPULayers != 0 {
			devices, err := infer.LlamaGPUs(lib)
			if err != nil {
				return nil, err
			}
			opts.GPUDevice, err = profile.Device(target, opts.GPUDevice, devices)
			if err != nil {
				return nil, err
			}
		}
	}
	if opts.Library != "" {
		opts.Backend = "llama"
	} else if opts.GPULayers != 0 || opts.GPUDevice != "" {
		return nil, errors.New("llama GPU options require TINGLY_INFER_LIB")
	}
	r, err := infer.Open(path, opts)
	if err != nil {
		return nil, err
	}
	if device, layers := r.GPUOffload(); device != "" {
		log.Printf("native llama model=%s gpu=%s requested_layers=%d", r.ID(), device, layers)
	}
	return r, nil
}

func ProbeNative(model string) (string, error) {
	r, err := openNative()
	if err != nil {
		return "", err
	}
	defer r.Close()
	if model != "auto" && r.ID() != model {
		return "", fmt.Errorf("expected model %q, loaded %q", model, r.ID())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res, err := r.Chat(ctx, []infer.Message{{Role: "user", Content: "Reply with OK."}}, infer.ChatOptions{MaxTokens: 1}, nil)
	if err != nil {
		return "", err
	}
	if res.CompletionTokens != 1 {
		return "", errors.New("native probe produced no tokens")
	}
	return r.ID(), nil
}

func (p *ClientPool) StartNative() (func(), error) {
	if os.Getenv("TINGLY_INFER_MODEL") == "" {
		return func() {}, nil
	}
	r, err := openNative()
	if err != nil {
		return nil, err
	}
	if !p.native.active.CompareAndSwap(nil, r) {
		r.Close()
		return nil, errors.New("native model already loaded")
	}
	return func() {
		if p.native.active.CompareAndSwap(r, nil) {
			r.Close()
		}
	}, nil
}

// Unsupported SDK endpoints must never leave the process.
type rejectTransport struct{}

func (rejectTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("native inference supports chat only")
}

func (s *nativeSlot) client(p *typ.Provider) OpenAIClientInterface {
	r := s.active.Load()
	if r == nil {
		return nil
	}
	base, err := newOpenAIClientWithTransport(p, typ.NativeInferBase, rejectTransport{})
	if err != nil {
		return nil
	}
	return &nativeClient{OpenAIClient: base, engine: r}
}

type nativeClient struct {
	*OpenAIClient
	engine infer.Backend
}

func (c *nativeClient) ListModels(context.Context) (*ModelListResult, error) {
	return &ModelListResult{Models: []string{c.engine.ID()}}, nil
}

// Respect SDK union/override semantics once per request. The actual engine
// receives typed Go values and emits callbacks, without a worker or SSE hop.
func (c *nativeClient) input(req openai.ChatCompletionNewParams) ([]infer.Message, infer.ChatOptions, error) {
	var in infer.ChatRequest
	data, err := json.Marshal(req)
	if err != nil {
		return nil, infer.ChatOptions{}, err
	}
	if len(data) > 32<<10 {
		return nil, infer.ChatOptions{}, errors.New("native chat input exceeds 32 KiB")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return nil, infer.ChatOptions{}, err
	}
	if in.Model != c.engine.ID() {
		return nil, infer.ChatOptions{}, errors.New("native model unavailable")
	}
	opt, err := in.Options()
	return in.Messages, opt, err
}

func nativePrefix(ctx context.Context) infer.PrefixKey {
	key := infer.PrefixKey{Scope: nativecache.Scope(ctx)}
	if sid := typ.GetSessionID(ctx); sid.Source == typ.SessionSourceHeader || sid.Source == typ.SessionSourceUser {
		key.SessionID = sid.Value
	}
	return key
}

func nativeUsage(r infer.Result) openai.CompletionUsage {
	u := openai.CompletionUsage{PromptTokens: int64(r.PromptTokens), CompletionTokens: int64(r.CompletionTokens), TotalTokens: int64(r.PromptTokens + r.CompletionTokens)}
	u.PromptTokensDetails.CacheWriteTokens = int64(r.CacheWriteTokens)
	u.PromptTokensDetails.CachedTokens = int64(r.CachedTokens)
	return u
}

func (c *nativeClient) ChatCompletionsNew(ctx context.Context, req openai.ChatCompletionNewParams) (*openai.ChatCompletion, error) {
	msgs, opt, err := c.input(req)
	if err != nil {
		return nil, err
	}
	opt.Prefix = nativePrefix(ctx)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	r, err := c.engine.Chat(ctx, msgs, opt, nil)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	message := openai.ChatCompletionMessage{Role: "assistant", Content: r.Text}
	if len(r.ToolCalls) > 0 {
		// Populate the SDK union's raw fields used by AsFunction.
		data, err := json.Marshal(r.ToolCalls)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &message.ToolCalls); err != nil {
			return nil, err
		}
	}
	return &openai.ChatCompletion{ID: fmt.Sprintf("chatcmpl-%d", now.UnixNano()), Model: c.engine.ID(), Object: "chat.completion", Created: now.Unix(), Usage: nativeUsage(r), Choices: []openai.ChatCompletionChoice{{Message: message, FinishReason: r.FinishReason}}}, nil
}

type nativeIterator struct {
	cancel   context.CancelFunc
	events   chan openai.ChatCompletionChunk
	current  openai.ChatCompletionChunk
	terminal error // producer writes before closing events, only read after EOF
	err      error
}

func (i *nativeIterator) Next() bool {
	ev, ok := <-i.events
	if !ok {
		i.err = i.terminal
		return false
	}
	i.current = ev
	return true
}
func (i *nativeIterator) Current() openai.ChatCompletionChunk { return i.current }
func (i *nativeIterator) Err() error                          { return i.err }
func (i *nativeIterator) Close() error                        { i.cancel(); return nil }

func (c *nativeClient) ChatCompletionsNewStreaming(ctx context.Context, req openai.ChatCompletionNewParams) *ssestream.Stream[openai.ChatCompletionChunk] {
	msgs, opt, err := c.input(req)
	if err != nil {
		return ssestream.NewStream[openai.ChatCompletionChunk](nil, err)
	}
	opt.Prefix = nativePrefix(ctx)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	it := &nativeIterator{cancel: cancel, events: make(chan openai.ChatCompletionChunk)}
	go func() {
		defer close(it.events)
		defer cancel()
		now := time.Now()
		base := openai.ChatCompletionChunk{ID: fmt.Sprintf("chatcmpl-%d", now.UnixNano()), Model: c.engine.ID(), Object: "chat.completion.chunk", Created: now.Unix()}
		send := func(ev openai.ChatCompletionChunk) error {
			select {
			case it.events <- ev:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		started := false
		delta := func(d openai.ChatCompletionChunkChoiceDelta, reason string) error {
			if !started {
				d.Role = "assistant"
				started = true
			}
			chunk := base
			chunk.Choices = []openai.ChatCompletionChunkChoice{{Delta: d, FinishReason: reason}}
			return send(chunk)
		}
		opt.OnToolCall = func(index int, call infer.ToolCall) error {
			tc := openai.ChatCompletionChunkChoiceDeltaToolCall{ID: call.ID, Type: "function", Index: int64(index)}
			tc.Function.Name = call.Function.Name
			if err := delta(openai.ChatCompletionChunkChoiceDelta{ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{tc}}, ""); err != nil {
				return err
			}
			args := openai.ChatCompletionChunkChoiceDeltaToolCall{Index: int64(index)}
			args.Function.Arguments = call.Function.Arguments
			return delta(openai.ChatCompletionChunkChoiceDelta{ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{args}}, "")
		}
		r, err := c.engine.Chat(ctx, msgs, opt, func(text string) error { return delta(openai.ChatCompletionChunkChoiceDelta{Content: text}, "") })
		if err != nil {
			it.terminal = err
			return
		}
		if it.terminal = delta(openai.ChatCompletionChunkChoiceDelta{}, r.FinishReason); it.terminal != nil {
			return
		}
		base.Usage = nativeUsage(r)
		it.terminal = send(base)
	}()
	return ssestream.NewStreamWithBetaIterator[openai.ChatCompletionChunk](it, nil)
}
