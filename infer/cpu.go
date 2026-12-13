package infer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/townsendmerino/goinfer/chat"
	"github.com/townsendmerino/goinfer/decoder"
	"github.com/townsendmerino/goinfer/tokenizer"
)

// CPU runs a pinned GGUF checkpoint without a native runtime.
// Close it after all requests have drained.
type CPU struct {
	*chatModel
	deviceBusy atomic.Bool
	model      *decoder.Model
}

// chatModel owns prompt construction and token interpretation for all engines.
type chatModel struct {
	encode    func([]tokenizer.Segment, bool) ([]int, error)
	decode    func(context.Context, []int, ChatOptions, decoder.SamplingParams, func(int) error) (int, error)
	vocabSize int
	vocabOnce sync.Once
	vocab     [][]byte
	id        string
	endpoint  *endpoint
	window    int
	tok       *tokenizer.Tokenizer
	template  *chat.Template
}

func OpenCPU(path string) (*CPU, error) {
	return OpenCPUWithOptions(path, CPUOptions{})
}

func OpenCPUWithOptions(path string, opts CPUOptions) (*CPU, error) {
	id, err := checkpointID(path)
	if err != nil {
		return nil, err
	}
	return loadCPU(path, id, opts)
}

func loadCPU(path, id string, opts CPUOptions) (*CPU, error) {
	opts, err := opts.resolve(id)
	if err != nil {
		return nil, err
	}

	if opts.Backend == "llama" {
		return nil, errors.New("use Open for llama")
	}
	base, err := prepareChat(path, id, opts.Context, nil)
	if err != nil {
		return nil, err
	}
	quant := opts.Quant
	if quant == "" || quant == "auto" {
		quant = "w8a8"
		if id == InklingID || opts.Backend != "cpu" {
			quant = "w4a8"
		}
	}
	options := decoder.Options{Backend: opts.Backend, KVShareOff: opts.Backend != "cpu" || opts.PrefixSlots > 0, Quant: "int8int8", DirectLoad: true, ResidentContext: opts.Context, CPUBatchDecode: decoder.CPUBatchOff}
	if opts.Backend != "cpu" {
		// KVShareOff alone still allows a continuation of an entire slot.
		// The worker has no GPU session identity, so disable that reuse too.
		options.Knobs = &decoder.Knobs{"GOINFER_NO_RESIDENT_REUSE": "1"}
		options.ResidentKVSlots = 1
	}
	if quant != "w8a8" {
		options.Quant = "int4"
		options.EmbedInt4 = quant == "w4a8-head4"
	}
	if id == InklingID {
		if quant != "w4a8" {
			return nil, errors.New("Inkling requires w4a8 with native experts")
		}
		quant = "w4a8-native-experts"
		if base.template.Name() != "inkling2" {
			return nil, errors.New("expected Inkling 2 template")
		}
		options.NativeExperts = true
	}
	if opts.Batch {
		options.CPUBatchDecode = decoder.CPUBatchOn
	}
	model, err := decoder.Load(path, options)
	if err != nil {
		return nil, err
	}
	if err := checkDevice(opts.Backend, opts.Context, model.EffectiveBackend(), model.ResidentActive(), model.ResidentContextCap()); err != nil {
		report := model.BackendReport()
		model.Close()
		return nil, fmt.Errorf("%w (%s)", err, report)
	}
	if opts.Batch && !model.EnableCPUBatch(opts.Parallel) {
		model.Close()
		return nil, fmt.Errorf("%s does not support batched CPU decode", id)
	}
	base.window = opts.Context
	base.vocabSize = model.Shape().Vocab
	m := &CPU{model: model, chatModel: base}
	m.decode = m.decodeGo
	m.endpoint = newEndpoint(base, opts, m.Close)
	m.endpoint.backend, m.endpoint.resident, m.endpoint.quant = model.EffectiveBackend(), model.ResidentActive(), quant
	m.endpoint.initCaches(opts, func() cacheState { return goCache{model.NewSession(min(opts.Context, 128))} })
	return m, nil
}

func (m *CPU) Capabilities() Capabilities { return m.endpoint.caps }
func (m *CPU) Chat(ctx context.Context, msgs []Message, opt ChatOptions, emit func(string) error) (Result, error) {
	return m.endpoint.run(ctx, msgs, opt, emit, sessionRequest{})
}
func (m *CPU) ID() string { return m.id }
func (m *CPU) Close() error {
	m.endpoint.closeCaches()
	return m.model.Close()
}
func (m *CPU) Handler() http.Handler { return modelHandler(map[string]*endpoint{m.id: m.endpoint}) }

type Message struct {
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Role       string     `json:"role"`
	Content    string     `json:"content"`
}

type goCache struct{ *decoder.Session }

func (g goCache) retained() int       { return len(g.Tokens()) }
func (goCache) dispose()              {}
func (g goCache) match(ids []int) int { return reusablePrefix(g.Tokens(), ids) }

type ChatOptions struct {
	Prefix            PrefixKey `json:"-"`
	leasePrefix       func([]int) cacheState
	Tools             []Tool
	ToolChoice        json.RawMessage
	ParallelToolCalls *bool
	OnToolCall        func(int, ToolCall) error
	onFirstToken      func() error
	session           cacheState
	EnableThinking    bool
	MaxTokens         int
	Temperature, TopP float64
	Seed              int64
}

// Chat takes the complete history. emit receives decoded text as it becomes
// available. Returning an error stops generation before the request slot is released.
func (m *chatModel) Chat(ctx context.Context, messages []Message, opt ChatOptions, emit func(string) error) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if opt.MaxTokens < 1 || opt.MaxTokens >= m.window {
		return Result{}, fmt.Errorf("max_tokens must be between 1 and %d", m.window-1)
	}
	if math.IsNaN(opt.Temperature) || opt.Temperature < 0 || opt.Temperature > 2 || math.IsNaN(opt.TopP) || opt.TopP < 0 || opt.TopP > 1 {
		return Result{}, errors.New("temperature must be in [0,2] and top_p in [0,1]")
	}
	if m.id == SmolID && len(opt.Tools) > 0 {
		return Result{}, errors.New("SmolLM2 supports text chat only")
	}
	system, turns, err := conversation(messages)
	if err != nil {
		return Result{}, err
	}
	plan, err := planTools(opt)
	if err != nil {
		return Result{}, err
	}

	template := m.template
	if opt.EnableThinking && m.id != Qwen3ID && m.id != Qwen35ID {
		return Result{}, errors.New("thinking requires Qwen3")
	}
	if m.id == Qwen3ID || m.id == Qwen35ID {
		mode := chat.ThinkOff
		if opt.EnableThinking {
			mode = chat.ThinkOn
		}
		template = template.WithThinking(mode)
	}
	var answerStart string
	if m.id == InklingID {
		// With effort zero the model can still open a thinking message.
		// Prefill the text-channel header and initialize the matching parser.
		template = template.WithThinking(chat.ThinkOff)
		if plan.required {
			// Inkling uses a channel, not ChatML wrappers. Only validated
			// function identifiers may appear in the trusted channel header.
			name := ""
			if len(plan.allowed) == 1 {
				for n := range plan.allowed {
					name = n
				}
			}
			answerStart = "<|message_model|>" + name + "<|content_invoke_tool_json|>"
		} else if len(plan.tools) == 0 {
			answerStart = "<|message_model|><|content_text|>"
		}
	}
	if plan.required {
		// Forced calls need the JSON grammar. Auto follows native XML
		// when the checkpoint declares that template.
		template = template.WithToolFormat(chat.ToolFormatHermes)
	} else if len(plan.tools) > 0 && template.DeclaresNativeTools() {
		template = template.WithToolFormat(chat.ToolFormatTemplate)
	}
	if len(opt.Tools) > 0 && !template.SupportsTools() {
		return Result{}, errors.New("unsupported tool template")
	}
	defs := plan.tools
	if len(defs) == 0 {
		for _, turn := range turns {
			if len(turn.ToolCalls) > 0 {
				return Result{}, errors.New("replay tool history with tools and tool_choice auto")
			}
		}
	}
	segments := template.RenderToolsSegments(system, turns, defs)
	if answerStart != "" {
		segments = append(segments, tokenizer.Segment{Text: answerStart, Special: true})
	}
	ids, err := m.encode(segments, false)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	if len(ids)+opt.MaxTokens > m.window {
		return Result{}, fmt.Errorf("conversation and generation exceed %d tokens", m.window)
	}
	params := decoder.SamplingParams{Temperature: opt.Temperature, TopP: opt.TopP, Seed: opt.Seed, StopIDs: template.StopIDs(m.tok)}
	if err := plan.constrain(m, template, &params); err != nil {
		return Result{}, err
	}
	if opt.leasePrefix != nil {
		opt.session = opt.leasePrefix(ids)
	}
	stream := m.tok.NewStream()
	result := Result{PromptTokens: len(ids), FinishReason: "stop"}
	var text strings.Builder
	write := func(piece string) error {
		if piece == "" {
			return nil
		}
		piece = strings.ToValidUTF8(piece, "�")
		text.WriteString(piece)
		if emit != nil {
			return emit(piece)
		}
		return nil
	}
	reply := toolReply{template: template, plan: plan, text: write, emit: opt.OnToolCall}
	if opener, ok := template.ToolCallOpener(); ok && len(plan.tools) > 0 {
		reply.prose = chat.NewBareAwareProseStreamer(opener)
	}
	// Only visible answer text reaches the client. The generation budget
	// includes all generated tokens, even when a reasoning block is truncated.
	splitter := template.NewReplySplitter(turns)
	if answerStart != "" {
		splitter.Push(answerStart)
	}
	push := func(piece string) error {
		if splitter != nil {
			_, piece = splitter.Push(piece)
		}
		return reply.push(piece)
	}
	cached, err := m.decode(ctx, ids, opt, params, func(id int) error {
		if result.CompletionTokens == 0 && opt.onFirstToken != nil {
			if err := opt.onFirstToken(); err != nil {
				return err
			}
		}
		result.CompletionTokens++
		piece, err := stream.Write(id)
		if err != nil {
			return fmt.Errorf("%w: %v", errBackend, err)
		}
		return push(piece)
	})
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := push(stream.Flush()); err != nil {
		return Result{}, err
	}
	if splitter != nil {
		_, tail, _ := splitter.Finish()
		if err := reply.push(tail); err != nil {
			return Result{}, err
		}
	}
	truncated := result.CompletionTokens == opt.MaxTokens
	if len(plan.tools) > 0 {
		if err := reply.finish(truncated, splitter.ToolCalls()); err != nil {
			return Result{}, err
		}
	}
	result.ToolCalls = reply.calls
	if truncated {
		result.FinishReason = "length"
	} else if len(result.ToolCalls) > 0 {
		result.FinishReason = "tool_calls"
	}
	result.CachedTokens = cached
	result.Text = text.String()
	return result, nil
}

func (m *CPU) decodeGo(ctx context.Context, ids []int, opt ChatOptions, params decoder.SamplingParams, yield func(int) error) (int, error) {
	// Direct Go callers bypass the HTTP semaphore. A second GPU request
	// would otherwise silently consume a CPU fallback while the slot is busy.
	if m.endpoint.resident {
		if !m.deviceBusy.CompareAndSwap(false, true) {
			return 0, errBusy
		}
		defer m.deviceBusy.Store(false)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	generate := m.model.Generate
	if kv, ok := opt.session.(goCache); ok && kv.Session != nil {
		generate = kv.Generate
	}
	tokens, gen := generate(ctx, ids, opt.MaxTokens, params)

	var err error
	for id := range tokens {
		// Drain even when the consumer cancels, before releasing the slot.
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = yield(id)
			if err != nil {
				cancel()
			}
		}
	}
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := gen.Err(); err != nil {
		return 0, fmt.Errorf("%w: %v", errBackend, err)
	}
	if m.endpoint.resident && gen.ResidentDeclined != "" {
		return 0, fmt.Errorf("%w: GPU declined generation: %s", errBackend, gen.ResidentDeclined)
	}
	return gen.PrefillReused, nil
}

func prepareChat(path, id string, window int, encode func([]tokenizer.Segment, bool) ([]int, error)) (*chatModel, error) {
	tok, err := tokenizer.LoadGGUF(path)
	if err != nil {
		return nil, err
	}
	if encode == nil {
		if reason := tok.PreTokenizerDecline(); reason != "" {
			return nil, fmt.Errorf("unsupported tokenizer: %s", reason)
		}
		encode = tok.EncodeSegments
	}
	template, err := chat.DetectFor(tok)
	if err != nil {
		return nil, err
	}
	if (id == Qwen3ID || id == Qwen35ID) && template.Reasoning() == nil {
		return nil, errors.New("Qwen3 template lacks thinking support")
	}
	return &chatModel{encode: encode, id: id, tok: tok, template: template, window: window}, nil
}
