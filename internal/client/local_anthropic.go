package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/v2"
	anthropicstream "github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"
	"github.com/tingly-dev/tingly-infer"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/sdkstream"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// LocalEngine is the in-process chat backend a local provider dispatches to.
// *localinfer.Manager implements it in production; tests inject a fake.
type LocalEngine interface {
	Chat(ctx context.Context, model string, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error)
	IDs() []string
	Close() error
}

// localAnthropicClient serves a local provider through the Anthropic client
// contract. Anthropic Messages calls map directly to infer's native block
// types; OpenAI clients reach the same client through TB's existing
// OpenAI-to-Anthropic conversion and stage pipeline.
type localAnthropicClient struct {
	provider *typ.Provider
	model    string
	engine   LocalEngine
	initErr  error
}

func newLocalAnthropicClient(provider *typ.Provider, model string, engine LocalEngine, initErr error) AnthropicClientInterface {
	return &localAnthropicClient{provider: provider, model: model, engine: engine, initErr: initErr}
}

func (c *localAnthropicClient) APIStyle() protocol.APIStyle { return protocol.APIStyleAnthropic }
func (c *localAnthropicClient) GetProvider() *typ.Provider  { return c.provider }
func (c *localAnthropicClient) Close() error                { return nil }
func (c *localAnthropicClient) Client() *anthropic.Client   { return nil }

func (c *localAnthropicClient) ListModels(context.Context) (*ModelListResult, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	return &ModelListResult{Models: c.engine.IDs()}, nil
}

func (c *localAnthropicClient) ready() error {
	if c.initErr != nil {
		return c.initErr
	}
	if c.engine == nil {
		return errors.New("local inference is not configured")
	}
	return nil
}

func (c *localAnthropicClient) MessagesCountTokens(context.Context, *anthropic.MessageCountTokensParams) (*anthropic.MessageTokensCount, error) {
	return nil, errors.New("local inference does not support count_tokens")
}

func (c *localAnthropicClient) BetaMessagesCountTokens(context.Context, *anthropic.BetaMessageCountTokensParams) (*anthropic.BetaMessageTokensCount, error) {
	return nil, errors.New("local inference does not support count_tokens")
}

// MessagesNew serves the Anthropic V1 wire by projecting the V1 request onto
// the Beta shape, running it natively, and downgrading the answer for V1.
func (c *localAnthropicClient) MessagesNew(ctx context.Context, req *anthropic.MessageNewParams) (*anthropic.Message, error) {
	beta, err := request.ConvertAnthropicV1ToBetaRequestWithError(req)
	if err != nil {
		return nil, err
	}
	msg, err := c.BetaMessagesNew(ctx, beta)
	if err != nil {
		return nil, err
	}
	v1, err := sdkstream.AnthropicV1Downgrade(msg)
	if err != nil {
		return nil, err
	}
	v1.Model = msg.Model
	return v1, nil
}

func (c *localAnthropicClient) MessagesNewStreaming(ctx context.Context, req *anthropic.MessageNewParams) *anthropicstream.Stream[anthropic.MessageStreamEventUnion] {
	beta, err := request.ConvertAnthropicV1ToBetaRequestWithError(req)
	if err != nil {
		return anthropicstream.NewStream[anthropic.MessageStreamEventUnion](nil, err)
	}
	return anthropicstream.NewStream[anthropic.MessageStreamEventUnion](newLocalStreamDecoder(ctx, c, beta), nil)
}

func (c *localAnthropicClient) BetaMessagesNew(ctx context.Context, req *anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error) {
	model, msgs, opt, err := c.prepare(req)
	if err != nil {
		return nil, err
	}
	res, err := c.engine.Chat(ctx, model, msgs, opt, nil)
	if err != nil {
		return nil, localUpstreamError(err)
	}
	raw, err := localMessageJSON(res, model)
	if err != nil {
		return nil, err
	}
	var msg anthropic.BetaMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, fmt.Errorf("local inference: encode message: %w", err)
	}
	return &msg, nil
}

func (c *localAnthropicClient) BetaMessagesNewStreaming(ctx context.Context, req *anthropic.BetaMessageNewParams) *anthropicstream.Stream[anthropic.BetaRawMessageStreamEventUnion] {
	if err := c.ready(); err != nil {
		return anthropicstream.NewStream[anthropic.BetaRawMessageStreamEventUnion](nil, localUpstreamError(err))
	}
	if _, _, _, err := c.prepare(req); err != nil {
		return anthropicstream.NewStream[anthropic.BetaRawMessageStreamEventUnion](nil, localUpstreamError(err))
	}
	return anthropicstream.NewStream[anthropic.BetaRawMessageStreamEventUnion](newLocalStreamDecoder(ctx, c, req), nil)
}

// localUpstreamError keeps infer's admission/policy classification visible to
// TB's error mapping while passing cancellation through unchanged.
func localUpstreamError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, infer.ErrBusy), errors.Is(err, infer.ErrWorker):
		return &protocol.HTTPStatusError{Status: http.StatusTooManyRequests, Message: err.Error(), Cause: err}
	case errors.Is(err, infer.ErrClosed):
		return &protocol.HTTPStatusError{Status: http.StatusServiceUnavailable, Message: err.Error(), Cause: err}
	case errors.Is(err, infer.ErrContextOverflow):
		return &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: err.Error(), Cause: err}
	case errors.Is(err, infer.ErrPolicy), errors.Is(err, infer.ErrUnsupported), errors.Is(err, infer.ErrIdentity):
		return &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: err.Error(), Cause: err}
	default:
		return err
	}
}

// localOpenAIClient is the OpenAI-contract view of a local provider. Chat and
// Responses traffic reaches the local Anthropic client through TB's protocol
// conversion; this wrapper answers model listing and reports other endpoints
// as unsupported instead of dialling a network URL.
type localOpenAIClient struct {
	provider *typ.Provider
	model    string
	engine   LocalEngine
	initErr  error
}

func newLocalOpenAIClient(provider *typ.Provider, model string, engine LocalEngine, initErr error) OpenAIClientInterface {
	return &localOpenAIClient{provider: provider, model: model, engine: engine, initErr: initErr}
}

var errLocalOpenAIUnsupported = errors.New("local inference: endpoint is not supported on the OpenAI client interface")

func (c *localOpenAIClient) unsupported() error {
	if c.initErr != nil {
		return c.initErr
	}
	return errLocalOpenAIUnsupported
}

func (c *localOpenAIClient) ChatCompletionsNew(context.Context, openai.ChatCompletionNewParams) (*openai.ChatCompletion, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) ChatCompletionsNewStreaming(context.Context, openai.ChatCompletionNewParams) *ssestream.Stream[openai.ChatCompletionChunk] {
	return ssestream.NewStream[openai.ChatCompletionChunk](nil, c.unsupported())
}
func (c *localOpenAIClient) ImagesGenerate(context.Context, openai.ImageGenerateParams) (*openai.ImagesResponse, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) ImagesEdit(context.Context, openai.ImageEditParams) (*openai.ImagesResponse, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) ResponsesNew(context.Context, responses.ResponseNewParams) (*responses.Response, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) ResponsesNewStreaming(context.Context, responses.ResponseNewParams) *ssestream.Stream[responses.ResponseStreamEventUnion] {
	return ssestream.NewStream[responses.ResponseStreamEventUnion](nil, c.unsupported())
}
func (c *localOpenAIClient) EmbeddingsNew(context.Context, openai.EmbeddingNewParams) (*openai.CreateEmbeddingResponse, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) DecisionsNew(context.Context, []byte) ([]byte, error) {
	return nil, c.unsupported()
}
func (c *localOpenAIClient) ListModels(context.Context) (*ModelListResult, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	if c.engine == nil {
		return nil, errors.New("local inference is not configured")
	}
	return &ModelListResult{Models: c.engine.IDs()}, nil
}
func (c *localOpenAIClient) Close() error                { return nil }
func (c *localOpenAIClient) GetProvider() *typ.Provider  { return c.provider }
func (c *localOpenAIClient) APIStyle() protocol.APIStyle { return protocol.APIStyleAnthropic }
func (c *localOpenAIClient) Client() *openai.Client      { return nil }

// --- Anthropic Beta request -> infer native types ---

type localRequest struct {
	Model         string           `json:"model"`
	MaxTokens     int              `json:"max_tokens"`
	System        []localTextBlock `json:"system"`
	Messages      []localMessage   `json:"messages"`
	Tools         []localTool      `json:"tools"`
	ToolChoice    json.RawMessage  `json:"tool_choice"`
	StopSequences []string         `json:"stop_sequences"`
	Temperature   *float64         `json:"temperature"`
	TopP          *float64         `json:"top_p"`
	TopK          *int             `json:"top_k"`
	Thinking      *localThinking   `json:"thinking"`
}

type localTextBlock struct {
	Type         string              `json:"type"`
	Text         string              `json:"text"`
	CacheControl *infer.CacheControl `json:"cache_control"`
}

type localMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type localBlock struct {
	Type         string              `json:"type"`
	Text         string              `json:"text"`
	Thinking     string              `json:"thinking"`
	Signature    string              `json:"signature"`
	Data         string              `json:"data"`
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Input        json.RawMessage     `json:"input"`
	ToolUseID    string              `json:"tool_use_id"`
	Content      json.RawMessage     `json:"content"`
	IsError      bool                `json:"is_error"`
	Source       *localMediaSource   `json:"source"`
	CacheControl *infer.CacheControl `json:"cache_control"`
}

// localMediaSource mirrors infer's image/audio source shape without naming
// the unexported contracts type; it converts to infer.Block.Source below.
type localMediaSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type localTool struct {
	Type         string              `json:"type"`
	Name         string              `json:"name"`
	Description  string              `json:"description"`
	InputSchema  json.RawMessage     `json:"input_schema"`
	CacheControl *infer.CacheControl `json:"cache_control"`
}

type localThinking struct {
	Type         string `json:"type"`
	BudgetTokens *int   `json:"budget_tokens"`
}

// prepare converts one TB-canonical Anthropic request into the native infer
// call. The request JSON is the Anthropic wire shape, which infer mirrors.
func (c *localAnthropicClient) prepare(req *anthropic.BetaMessageNewParams) (string, []infer.Message, infer.ChatOptions, error) {
	if err := c.ready(); err != nil {
		return "", nil, infer.ChatOptions{}, err
	}
	if req == nil {
		return "", nil, infer.ChatOptions{}, errors.New("local inference: nil request")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return "", nil, infer.ChatOptions{}, fmt.Errorf("local inference: marshal request: %w", err)
	}
	var wire localRequest
	if err := json.Unmarshal(data, &wire); err != nil {
		return "", nil, infer.ChatOptions{}, fmt.Errorf("local inference: decode request: %w", err)
	}
	model := wire.Model
	if model == "" {
		model = c.model
	}
	if model == "" {
		return "", nil, infer.ChatOptions{}, errors.New("local inference: model is required")
	}
	if wire.MaxTokens <= 0 {
		return "", nil, infer.ChatOptions{}, &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: "max_tokens must be a positive integer"}
	}

	opt := infer.ChatOptions{MaxTokens: wire.MaxTokens, Stop: wire.StopSequences}
	if wire.Temperature != nil {
		opt.Temperature = *wire.Temperature
	}
	if wire.TopP != nil {
		opt.TopP = *wire.TopP
	}
	if wire.TopK != nil {
		opt.TopK = *wire.TopK
	}
	if wire.Thinking != nil {
		switch wire.Thinking.Type {
		case "", "disabled":
			opt.EnableThinking = false
		case "enabled":
			opt.EnableThinking = true
			if wire.Thinking.BudgetTokens != nil {
				opt.ThinkingBudget = *wire.Thinking.BudgetTokens
			}
		default:
			return "", nil, infer.ChatOptions{}, &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: fmt.Sprintf("local inference: unsupported thinking type %q", wire.Thinking.Type)}
		}
	}
	for _, b := range wire.System {
		opt.SystemBlocks = append(opt.SystemBlocks, infer.Block{Type: infer.BlockText, Text: b.Text, CacheControl: b.CacheControl})
	}
	tools, err := convertTools(wire.Tools)
	if err != nil {
		return "", nil, infer.ChatOptions{}, err
	}
	opt.Tools = tools
	if len(wire.ToolChoice) > 0 && string(wire.ToolChoice) != "null" {
		choice, parallel, err := convertToolChoice(wire.ToolChoice)
		if err != nil {
			return "", nil, infer.ChatOptions{}, err
		}
		opt.ToolChoice = choice
		opt.ParallelToolCalls = parallel
	}

	msgs := make([]infer.Message, 0, len(wire.Messages))
	for _, m := range wire.Messages {
		blocks, err := convertContent(m.Role, m.Content)
		if err != nil {
			return "", nil, infer.ChatOptions{}, err
		}
		if m.Role == "system" {
			for _, b := range blocks {
				if b.Type != infer.BlockText {
					return "", nil, infer.ChatOptions{}, errors.New("local inference: system messages accept text only")
				}
				opt.SystemBlocks = append(opt.SystemBlocks, b)
			}
			continue
		}
		if m.Role != "user" && m.Role != "assistant" {
			return "", nil, infer.ChatOptions{}, fmt.Errorf("local inference: unsupported message role %q", m.Role)
		}
		msgs = append(msgs, infer.Message{Role: m.Role, Blocks: blocks})
	}
	return model, msgs, opt, nil
}

func convertContent(role string, raw json.RawMessage) ([]infer.Block, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, err
		}
		if text == "" && role == "assistant" {
			return nil, nil
		}
		return []infer.Block{{Type: infer.BlockText, Text: text}}, nil
	}
	var blocks []localBlock
	if err := json.Unmarshal(trimmed, &blocks); err != nil {
		return nil, fmt.Errorf("local inference: decode %s content: %w", role, err)
	}
	out := make([]infer.Block, 0, len(blocks))
	for _, b := range blocks {
		block, err := convertBlock(b)
		if err != nil {
			return nil, err
		}
		if block.Type == "" {
			continue
		}
		out = append(out, block)
	}
	return out, nil
}

func convertBlock(b localBlock) (infer.Block, error) {
	block := infer.Block{
		Type:         b.Type,
		Text:         b.Text,
		Thinking:     b.Thinking,
		Signature:    b.Signature,
		Data:         b.Data,
		ID:           b.ID,
		Name:         b.Name,
		ToolUseID:    b.ToolUseID,
		IsError:      b.IsError,
		CacheControl: b.CacheControl,
	}
	if b.Source != nil {
		raw, err := json.Marshal(map[string]any{"type": b.Type, "source": b.Source})
		if err != nil {
			return infer.Block{}, err
		}
		var tmp infer.Block
		if err := json.Unmarshal(raw, &tmp); err != nil {
			return infer.Block{}, err
		}
		block.Source = tmp.Source
	}
	switch b.Type {
	case infer.BlockText, "image", "audio", infer.BlockThinking, infer.BlockRedactedThinking:
		return block, nil
	case infer.BlockToolUse:
		if len(bytes.TrimSpace(b.Input)) == 0 || string(bytes.TrimSpace(b.Input)) == "null" {
			block.Input = json.RawMessage(`{}`)
		} else {
			block.Input = b.Input
		}
		return block, nil
	case infer.BlockToolResult:
		content, err := convertToolResultContent(b.Content)
		if err != nil {
			return infer.Block{}, err
		}
		block.Content = content
		return block, nil
	default:
		return infer.Block{}, &protocol.HTTPStatusError{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("local inference: unsupported content block type %q", b.Type),
		}
	}
}

func convertToolResultContent(raw json.RawMessage) ([]infer.Block, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, err
		}
		return []infer.Block{{Type: infer.BlockText, Text: text}}, nil
	}
	var blocks []localBlock
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &blocks); err != nil {
			return nil, fmt.Errorf("local inference: decode tool_result content: %w", err)
		}
	} else {
		var one localBlock
		if err := json.Unmarshal(trimmed, &one); err != nil {
			return nil, fmt.Errorf("local inference: decode tool_result content: %w", err)
		}
		blocks = []localBlock{one}
	}
	out := make([]infer.Block, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "" {
			b.Type = infer.BlockText
		}
		if b.Type != infer.BlockText {
			return nil, &protocol.HTTPStatusError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("local inference: tool_result content block %q is not supported", b.Type),
			}
		}
		out = append(out, infer.Block{Type: infer.BlockText, Text: b.Text, CacheControl: b.CacheControl})
	}
	return out, nil
}

func convertTools(tools []localTool) ([]infer.Tool, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]infer.Tool, 0, len(tools))
	for _, t := range tools {
		if t.Name == "" {
			return nil, &protocol.HTTPStatusError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("local inference: unsupported server tool type %q", t.Type),
			}
		}
		var tool infer.Tool
		tool.Type = "function"
		tool.Function.Name = t.Name
		tool.Function.Description = t.Description
		tool.Function.Parameters = t.InputSchema
		tool.CacheControl = t.CacheControl
		out = append(out, tool)
	}
	return out, nil
}

func convertToolChoice(raw json.RawMessage) (json.RawMessage, *bool, error) {
	var tc struct {
		Type                   string `json:"type"`
		Name                   string `json:"name"`
		DisableParallelToolUse *bool  `json:"disable_parallel_tool_use"`
	}
	if err := json.Unmarshal(raw, &tc); err != nil {
		return nil, nil, fmt.Errorf("local inference: decode tool_choice: %w", err)
	}
	var parallel *bool
	if tc.DisableParallelToolUse != nil && *tc.DisableParallelToolUse {
		f := false
		parallel = &f
	}
	switch tc.Type {
	case "", "auto":
		return nil, parallel, nil
	case "any":
		return json.RawMessage(`"required"`), parallel, nil
	case "none":
		return json.RawMessage(`"none"`), parallel, nil
	case "tool":
		if tc.Name == "" {
			return nil, nil, &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: "local inference: tool_choice tool requires a name"}
		}
		choice, err := json.Marshal(map[string]any{
			"type":     "function",
			"function": map[string]string{"name": tc.Name},
		})
		if err != nil {
			return nil, nil, err
		}
		return choice, parallel, nil
	default:
		return nil, nil, &protocol.HTTPStatusError{Status: http.StatusBadRequest, Message: fmt.Sprintf("local inference: unsupported tool_choice type %q", tc.Type)}
	}
}

// --- infer Result -> Anthropic Beta wire JSON ---

func localMessageID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "msg_" + hex.EncodeToString(b[:])
}

func localStopReason(res infer.Result) string {
	if res.StopReason != "" {
		return res.StopReason
	}
	switch res.FinishReason {
	case "length":
		return infer.StopMaxTokens
	case "tool_calls":
		return infer.StopToolUse
	default:
		return infer.StopEndTurn
	}
}

func localContentJSON(blocks []infer.Block, fallbackText string) []any {
	out := make([]any, 0, len(blocks))
	for _, b := range blocks {
		switch b.Type {
		case infer.BlockThinking:
			out = append(out, map[string]any{"type": "thinking", "thinking": b.Thinking, "signature": b.Signature})
		case infer.BlockText:
			out = append(out, map[string]any{"type": "text", "text": b.Text})
		case infer.BlockToolUse:
			input := b.Input
			if len(bytes.TrimSpace(input)) == 0 || string(bytes.TrimSpace(input)) == "null" {
				input = json.RawMessage(`{}`)
			}
			out = append(out, map[string]any{"type": "tool_use", "id": b.ID, "name": b.Name, "input": input})
		}
	}
	if len(out) == 0 && fallbackText != "" {
		out = append(out, map[string]any{"type": "text", "text": fallbackText})
	}
	return out
}

func localUsageJSON(u infer.Usage) map[string]any {
	return map[string]any{
		"input_tokens":                u.InputTokens,
		"output_tokens":               u.OutputTokens,
		"cache_read_input_tokens":     u.CacheReadInputTokens,
		"cache_creation_input_tokens": u.CacheCreationInputTokens,
		"cache_creation": map[string]any{
			"ephemeral_5m_input_tokens": u.CacheCreation.Ephemeral5mInputTokens,
			"ephemeral_1h_input_tokens": u.CacheCreation.Ephemeral1hInputTokens,
		},
	}
}

func localMessageJSON(res infer.Result, model string) ([]byte, error) {
	var stopSequence any
	if res.StopSequence != "" {
		stopSequence = res.StopSequence
	}
	return json.Marshal(map[string]any{
		"id":            localMessageID(),
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       localContentJSON(res.Blocks, res.Text),
		"stop_reason":   localStopReason(res),
		"stop_sequence": stopSequence,
		"usage":         localUsageJSON(res.Usage()),
	})
}

// localStreamDecoder implements anthropicstream.Decoder over a local model
// generation, so TB's existing SDK-stream writers consume native events with
// no HTTP or SSE hop between TB and infer.
type localStreamDecoder struct {
	ctx    context.Context
	cancel context.CancelFunc
	events chan anthropicstream.Event
	cur    anthropicstream.Event
	err    error
	done   chan struct{}
}

func newLocalStreamDecoder(ctx context.Context, c *localAnthropicClient, req *anthropic.BetaMessageNewParams) *localStreamDecoder {
	sctx, cancel := context.WithCancel(ctx)
	d := &localStreamDecoder{
		ctx:    sctx,
		cancel: cancel,
		events: make(chan anthropicstream.Event),
		done:   make(chan struct{}),
	}
	go d.run(c, req)
	return d
}

func (d *localStreamDecoder) Next() bool {
	ev, ok := <-d.events
	if !ok {
		return false
	}
	d.cur = ev
	return true
}

func (d *localStreamDecoder) Event() anthropicstream.Event { return d.cur }
func (d *localStreamDecoder) Err() error                   { return d.err }

func (d *localStreamDecoder) Close() error {
	d.cancel()
	<-d.done
	return nil
}

func (d *localStreamDecoder) emit(payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var typ string
	if m, ok := payload.(map[string]any); ok {
		typ, _ = m["type"].(string)
	}
	select {
	case d.events <- anthropicstream.Event{Type: typ, Data: data}:
		return nil
	case <-d.ctx.Done():
		return d.ctx.Err()
	}
}

func (d *localStreamDecoder) run(c *localAnthropicClient, req *anthropic.BetaMessageNewParams) {
	defer close(d.done)
	defer close(d.events)
	model, msgs, opt, err := c.prepare(req)
	if err != nil {
		d.err = localUpstreamError(err)
		return
	}
	id := localMessageID()
	if err := d.emit(map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            id,
			"type":          "message",
			"role":          "assistant",
			"model":         model,
			"content":       []any{},
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]any{
				"input_tokens":                0,
				"output_tokens":               0,
				"cache_read_input_tokens":     0,
				"cache_creation_input_tokens": 0,
			},
		},
	}); err != nil {
		if !errors.Is(err, context.Canceled) {
			d.err = err
		}
		return
	}

	opt.OnBlock = func(ev infer.BlockEvent) error {
		block := ev.Block
		switch ev.Kind {
		case infer.BlockStart:
			cb := map[string]any{"type": block.Type}
			switch block.Type {
			case infer.BlockThinking:
				cb["thinking"] = ""
				cb["signature"] = ""
			case infer.BlockToolUse:
				cb["id"] = block.ID
				cb["name"] = block.Name
				cb["input"] = map[string]any{}
			default:
				cb["text"] = ""
			}
			return d.emit(map[string]any{"type": "content_block_start", "index": ev.Index, "content_block": cb})
		case infer.BlockDelta:
			delta := map[string]any{"type": block.Type + "_delta"}
			switch block.Type {
			case infer.BlockThinking:
				delta["type"] = "thinking_delta"
				delta["thinking"] = block.Thinking
			case infer.BlockToolUse:
				delta["type"] = "input_json_delta"
				delta["partial_json"] = string(block.Input)
			default:
				delta["type"] = "text_delta"
				delta["text"] = block.Text
			}
			return d.emit(map[string]any{"type": "content_block_delta", "index": ev.Index, "delta": delta})
		case infer.BlockStop:
			return d.emit(map[string]any{"type": "content_block_stop", "index": ev.Index})
		}
		return nil
	}

	res, err := c.engine.Chat(d.ctx, model, msgs, opt, nil)
	opt.OnBlock = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			d.err = err
			return
		}
		errType := "api_error"
		switch {
		case errors.Is(err, infer.ErrBusy), errors.Is(err, infer.ErrWorker):
			errType = "overloaded_error"
		case errors.Is(err, infer.ErrContextOverflow), errors.Is(err, infer.ErrPolicy), errors.Is(err, infer.ErrUnsupported):
			errType = "invalid_request_error"
		}
		_ = d.emit(map[string]any{
			"type":  "error",
			"error": map[string]any{"type": errType, "message": err.Error()},
		})
		return
	}

	var stopSequence any
	if res.StopSequence != "" {
		stopSequence = res.StopSequence
	}
	u := res.Usage()
	if err := d.emit(map[string]any{
		"type":  "message_delta",
		"delta": map[string]any{"stop_reason": localStopReason(res), "stop_sequence": stopSequence},
		"usage": localUsageJSON(u),
	}); err != nil {
		return
	}
	_ = d.emit(map[string]any{"type": "message_stop"})
}
