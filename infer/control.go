package infer

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Policy is fixed for the lifetime of one loaded model. Zero values preserve
// the backend's limits. A policy can only narrow available features.
type Policy struct {
	MaxOutputTokens int  `json:"max_output_tokens"`
	DisableTools    bool `json:"disable_tools"`
	DisableThinking bool `json:"disable_thinking"`
}

// Capabilities describes what a loaded model can provide before operator
// restrictions. Batch and cache support refer to the configured instance.
type Capabilities struct {
	PrefixCache  bool `json:"prefix_cache"`
	Streaming    bool `json:"streaming"`
	Tools        bool `json:"tools"`
	Thinking     bool `json:"thinking"`
	SessionCache bool `json:"session_cache"`
	DynamicBatch bool `json:"dynamic_batch"`
	CPUBatch     bool `json:"cpu_batch"`
	LayerOffload bool `json:"layer_offload"`
}

// Status contains no model paths, credentials, prompts or session IDs.
type Status struct {
	PrefixCache  *PrefixStats `json:"prefix_cache,omitempty"`
	BatchStats   *BatchStats  `json:"batch_stats,omitempty"`
	VRAM         *VRAMStatus  `json:"vram,omitempty"`
	Backend      string       `json:"backend"`
	Quant        string       `json:"quant"`
	Resident     bool         `json:"resident"`
	GPUDevice    string       `json:"gpu_device"`
	GPULayers    int          `json:"gpu_layers_requested"`
	Context      int          `json:"context"`
	Parallel     int          `json:"parallel"`
	Active       int          `json:"active"`
	Queue        int          `json:"queue"`
	Waiting      int          `json:"waiting"`
	Batch        bool         `json:"cpu_batch"`
	SessionLimit int          `json:"session_limit"`
	Sessions     int          `json:"sessions"`
	IdleTTL      string       `json:"session_idle_ttl,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
	Policy       Policy       `json:"policy"`
}

var ErrPolicy = errors.New("inference policy rejected request")
var ErrUnsupported = errors.New("unsupported inference capability")

func (o CPUOptions) resolve(id string) (CPUOptions, error) {
	o, err := o.normalized()
	if err != nil {
		return o, err
	}
	if o.PrefixSlots > 0 && (!supportsSequences(id) || (o.Backend != "cpu" && o.Backend != "llama")) {
		return o, fmt.Errorf("%w: prefix cache for %s on %s", ErrUnsupported, id, o.Backend)
	}
	if id == InklingID {
		if o.Parallel != 1 || o.Sessions > 0 {
			return o, errors.New("Inkling requires parallel=1 and sessions=0")
		}
		o.Context = min(o.Context, 512)
	}
	if o.Policy.MaxOutputTokens < 0 || o.Policy.MaxOutputTokens >= o.Context {
		return o, fmt.Errorf("max output tokens must be 0..%d", o.Context-1)
	}
	if o.SessionTTL < 0 || o.SessionTTL > 0 && o.Sessions == 0 && o.PrefixSlots == 0 {
		return o, errors.New("session TTL must be positive with caching enabled, or zero for default")
	}
	if o.Backend == "llama" {
		if (o.Sessions > 0 || o.Batch) && !supportsSequences(id) {
			return o, fmt.Errorf("%w: llama sequence management for %s", ErrUnsupported, id)
		}
		if o.Quant != "" && o.Quant != "auto" {
			return o, fmt.Errorf("%w: llama uses GGUF quantization", ErrUnsupported)
		}
	} else {
		if o.Library != "" {
			return o, errors.New("library requires llama backend")
		}
		if err := o.validateDevice(id); err != nil {
			return o, err
		}
	}
	return o, nil
}

func newEndpoint(m *chatModel, o CPUOptions, closeModel func() error) *endpoint {
	caps := Capabilities{
		Streaming: true, Tools: m.id != SmolID && m.template.SupportsTools(),
		Thinking:     (m.id == Qwen3ID || m.id == Qwen35ID) && m.template.Reasoning() != nil,
		SessionCache: o.Sessions > 0,
		PrefixCache:  o.PrefixSlots > 0,
		DynamicBatch: o.Batch && o.Backend == "llama",
		CPUBatch:     o.Batch && o.GPULayers == 0,
		LayerOffload: o.GPULayers != 0,
	}
	return &endpoint{caps: caps, policy: o.Policy, backend: o.Backend, batch: o.Batch, window: o.Context,
		slots: make(chan struct{}, o.Parallel), pending: make(chan struct{}, o.Queue), wait: o.QueueTimeout,
		generate: m.Chat, close: closeModel}
}

func (e *endpoint) status() Status {
	s := Status{VRAM: e.account.status(), Backend: e.backend, Quant: e.quant, Resident: e.resident, GPUDevice: e.gpuDevice, GPULayers: e.gpuLayers,
		Context: e.window, Parallel: cap(e.slots), Active: len(e.slots), Queue: cap(e.pending), Waiting: len(e.pending),
		Batch: e.batch && e.gpuLayers == 0, Capabilities: e.caps, Policy: e.policy}
	if e.batchStats != nil {
		s.BatchStats = e.batchStats()
	}
	if p := e.prefixes; p != nil {
		p.mu.Lock()
		s.PrefixCache = &PrefixStats{Slots: p.limit, Entries: len(p.entries), MinTokens: p.minTokens, Hits: p.hits, ReusedTokens: p.reused}
		p.mu.Unlock()
	}
	if p := e.sessions; p != nil {
		p.mu.Lock()
		s.SessionLimit, s.Sessions, s.IdleTTL = p.limit, len(p.entries), p.idleTTL().String()
		p.mu.Unlock()
	}
	return s
}

func (e *endpoint) check(msgs []Message, opt ChatOptions, stream, session bool) error {
	if e.policy.MaxOutputTokens > 0 && opt.MaxTokens > e.policy.MaxOutputTokens {
		return fmt.Errorf("%w: max_tokens exceeds %d", ErrPolicy, e.policy.MaxOutputTokens)
	}
	if session && e.sessions == nil {
		return fmt.Errorf("%w: session caching disabled", ErrUnsupported)
	}
	if stream && !e.caps.Streaming {
		return fmt.Errorf("%w: streaming", ErrUnsupported)
	}
	if opt.EnableThinking {
		if e.policy.DisableThinking {
			return fmt.Errorf("%w: thinking disabled", ErrPolicy)
		}
		if !e.caps.Thinking {
			return fmt.Errorf("%w: thinking", ErrUnsupported)
		}
	}
	tools := len(opt.Tools) > 0
	for _, msg := range msgs {
		if msg.Role == "tool" || len(msg.ToolCalls) > 0 {
			tools = true
			break
		}
	}
	if tools {
		if e.policy.DisableTools {
			return fmt.Errorf("%w: tools disabled", ErrPolicy)
		}
		if !e.caps.Tools {
			return fmt.Errorf("%w: tools", ErrUnsupported)
		}
	}
	return nil
}

type sessionRequest struct {
	key, owner string
	publish    func(string)
}

// run is the sole admission point. Validate before reserving a slot or
// evicting another session. A failed or canceled generation invalidates KV.
func (e *endpoint) run(ctx context.Context, msgs []Message, opt ChatOptions, emit func(string) error, s sessionRequest) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := e.check(msgs, opt, emit != nil, s.key != ""); err != nil {
		return Result{}, err
	}
	if err := e.acquire(ctx); err != nil {
		return Result{}, err
	}
	defer func() { <-e.slots }()
	keep := false
	var result Result
	var err error
	if s.key != "" {
		key, entry, err := e.sessions.take(s.key, s.owner)
		if err != nil {
			return Result{}, err
		}
		defer func() { e.sessions.release(key, keep) }()
		opt.session = entry.session
		s.publish(key)
	} else if e.prefixes != nil && opt.Prefix.Scope != "" {
		prefix := opt.Prefix
		var key string
		opt.leasePrefix = func(ids []int) cacheState {
			var state cacheState
			key, state = e.prefixes.takePrefix(prefix, ids)
			return state
		}
		defer func() {
			if key != "" {
				e.prefixes.finish(key, keep, result.CachedTokens)
			}
		}()
	}
	result, err = e.generate(ctx, msgs, opt, emit)
	if err == nil {
		err = ctx.Err()
	}
	keep = err == nil
	return result, err
}

type chatFunc func(context.Context, []Message, ChatOptions, func(string) error) (Result, error)

type endpoint struct {
	prefixes   *sessionPool
	batchStats func() *BatchStats
	account    *deviceAccount
	caps       Capabilities
	policy     Policy
	gpuDevice  string
	gpuLayers  int
	backend    string
	resident   bool
	quant      string
	sessions   *sessionPool
	generate   chatFunc
	slots      chan struct{}
	pending    chan struct{}
	wait       time.Duration
	batch      bool
	window     int
	close      func() error
}
