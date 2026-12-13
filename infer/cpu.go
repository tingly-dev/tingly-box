package infer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/townsendmerino/goinfer/chat"
	"github.com/townsendmerino/goinfer/decoder"
	"github.com/townsendmerino/goinfer/tokenizer"
)

// CPU runs a pinned GGUF checkpoint without a native runtime.
// Close it after all requests have drained.
type CPU struct {
	deviceBusy atomic.Bool
	id         string
	endpoint   *endpoint
	window     int
	model      *decoder.Model
	tok        *tokenizer.Tokenizer
	template   *chat.Template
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
	opts, err := opts.normalized()
	if err != nil {
		return nil, err
	}

	if err := opts.validateDevice(id); err != nil {
		return nil, err
	}
	tok, err := tokenizer.LoadGGUF(path)
	if err != nil {
		return nil, err
	}
	if reason := tok.PreTokenizerDecline(); reason != "" {
		return nil, fmt.Errorf("unsupported tokenizer: %s", reason)
	}
	template, err := chat.DetectFor(tok)
	if err != nil {
		return nil, err
	}
	if (id == Qwen3ID || id == Qwen35ID) && template.Reasoning() == nil {
		return nil, errors.New("Qwen3 template lacks thinking support")
	}
	quant := opts.Quant
	if quant == "" || quant == "auto" {
		quant = "w8a8"
		if id == InklingID || opts.Backend != "cpu" {
			quant = "w4a8"
		}
	}
	options := decoder.Options{Backend: opts.Backend, KVShareOff: opts.Backend != "cpu", Quant: "int8int8", DirectLoad: true, ResidentContext: opts.Context, CPUBatchDecode: decoder.CPUBatchOff}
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
		if template.Name() != "inkling2" {
			return nil, errors.New("expected Inkling 2 template")
		}
		if opts.Sessions > 0 || opts.Parallel != 1 {
			return nil, errors.New("Inkling requires parallel=1 and sessions=0")
		}
		opts.Context = min(opts.Context, 512)
		options.ResidentContext = opts.Context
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
	m := &CPU{id: id, model: model, tok: tok, template: template, window: opts.Context}
	m.endpoint = &endpoint{backend: model.EffectiveBackend(), resident: model.ResidentActive(), quant: quant, generate: m.Chat, close: m.Close, slots: make(chan struct{}, opts.Parallel), pending: make(chan struct{}, opts.Queue), wait: opts.QueueTimeout, batch: opts.Batch, window: opts.Context}
	if opts.Sessions > 0 {
		m.endpoint.sessions = &sessionPool{limit: opts.Sessions, entries: make(map[string]*cacheEntry), create: func() *decoder.Session { return model.NewSession(min(opts.Context, 128)) }}
	}
	return m, nil
}

func (m *CPU) ID() string { return m.id }
func (m *CPU) Close() error {
	if m.endpoint.sessions != nil {
		m.endpoint.sessions.close()
	}
	return m.model.Close()
}
func (m *CPU) Handler() http.Handler { return modelHandler(map[string]*endpoint{m.id: m.endpoint}) }

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatOptions struct {
	session           *decoder.Session
	EnableThinking    bool
	MaxTokens         int
	Temperature, TopP float64
	Seed              int64
}

func conversation(messages []Message) (string, []chat.Turn, error) {
	system := ""
	if len(messages) > 0 && messages[0].Role == "system" {
		system = messages[0].Content
		if system == "" {
			return "", nil, errors.New("expected nonempty system message")
		}
		messages = messages[1:]
	}
	if len(messages)%2 == 0 {
		return "", nil, errors.New("expected a conversation ending with a user message")
	}
	turns := make([]chat.Turn, len(messages))
	for i, msg := range messages {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if msg.Role != role || msg.Content == "" {
			return "", nil, fmt.Errorf("expected nonempty %s message at turn %d", role, i+1)
		}
		turns[i] = chat.Turn{Role: role, Content: msg.Content}
	}
	return system, turns, nil
}

// Chat takes the complete history. emit receives decoded text as it becomes
// available. Returning an error stops generation before the request slot is released.
func (m *CPU) Chat(ctx context.Context, messages []Message, opt ChatOptions, emit func(string) error) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if opt.MaxTokens < 1 || opt.MaxTokens >= m.window {
		return Result{}, fmt.Errorf("max_tokens must be between 1 and %d", m.window-1)
	}
	if math.IsNaN(opt.Temperature) || opt.Temperature < 0 || opt.Temperature > 2 || math.IsNaN(opt.TopP) || opt.TopP < 0 || opt.TopP > 1 {
		return Result{}, errors.New("temperature must be in [0,2] and top_p in [0,1]")
	}
	system, turns, err := conversation(messages)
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
		answerStart = "<|message_model|><|content_text|>"
	}
	segments := template.RenderSegments(system, turns)
	if answerStart != "" {
		segments = append(segments, tokenizer.Segment{Text: answerStart, Special: true})
	}
	ids, err := m.tok.EncodeSegments(segments, false)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	if len(ids)+opt.MaxTokens > m.window {
		return Result{}, fmt.Errorf("conversation and generation exceed %d tokens", m.window)
	}
	// Direct Go callers bypass the HTTP semaphore. A second GPU request
	// would otherwise silently consume a CPU fallback while the slot is busy.
	if m.endpoint.resident {
		if !m.deviceBusy.CompareAndSwap(false, true) {
			return Result{}, errBusy
		}
		defer m.deviceBusy.Store(false)
	}
	params := decoder.SamplingParams{Temperature: opt.Temperature, TopP: opt.TopP, Seed: opt.Seed, StopIDs: template.StopIDs(m.tok)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	generate := m.model.Generate
	if opt.session != nil {
		generate = opt.session.Generate
	}
	tokens, gen := generate(ctx, ids, opt.MaxTokens, params)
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
		return write(piece)
	}
	for id := range tokens {
		// Drain the producer after a callback failure or client cancellation.
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			continue
		}
		result.CompletionTokens++
		var piece string
		piece, err = stream.Write(id)
		if err != nil {
			err = fmt.Errorf("%w: %v", errBackend, err)
		} else {
			err = push(piece)
		}
		if err != nil {
			cancel()
		}
	}
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := gen.Err(); err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	if m.endpoint.resident && gen.ResidentDeclined != "" {
		return Result{}, fmt.Errorf("%w: GPU declined generation: %s", errBackend, gen.ResidentDeclined)
	}
	if err := push(stream.Flush()); err != nil {
		return Result{}, err
	}
	if splitter != nil {
		_, tail, _ := splitter.Finish()
		if err := write(tail); err != nil {
			return Result{}, err
		}
	}
	if result.CompletionTokens == opt.MaxTokens {
		result.FinishReason = "length"
	}
	result.CachedTokens = gen.PrefillReused
	result.Text = text.String()
	return result, nil
}
