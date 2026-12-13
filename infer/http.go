package infer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"time"
)

// ChatRequest is the supported subset of Chat Completions inputs.
type ChatRequest struct {
	Tools             []Tool          `json:"tools"`
	ToolChoice        json.RawMessage `json:"tool_choice"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls"`
	EnableThinking    bool            `json:"enable_thinking"`
	Model             string          `json:"model"`
	Messages          []Message       `json:"messages"`
	TopP              float64         `json:"top_p"`
	Seed              int64           `json:"seed"`
	StreamOptions     *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
	MaxTokens           *int    `json:"max_tokens"`
	MaxCompletionTokens *int    `json:"max_completion_tokens"`
	Stream              bool    `json:"stream"`
	Temperature         float64 `json:"temperature"`
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// Handler exposes a small OpenAI-compatible subset for a trusted loopback listener.
func (m *Model) Handler() http.Handler {
	return handler(ModelID, 2, m.Generate)
}

var errBackend = errors.New("inference backend failed")

func handler(modelID string, concurrency int, generate func(context.Context, string, int) (Result, error)) http.Handler {
	return chatHandler(modelID, concurrency, func(ctx context.Context, msgs []Message, opt ChatOptions, emit func(string) error) (Result, error) {
		if len(opt.Tools) > 0 || len(opt.ToolChoice) > 0 || opt.EnableThinking || emit != nil || opt.Temperature != 0 || opt.TopP != 0 || opt.Seed != 0 || len(msgs) != 1 || msgs[0].Role != "user" {
			return Result{}, errors.New("this backend supports a single user message with greedy decoding and stream=false")
		}
		return generate(ctx, msgs[0].Content, opt.MaxTokens)
	})
}

type chatFunc func(context.Context, []Message, ChatOptions, func(string) error) (Result, error)

func chatHandler(modelID string, concurrency int, generate chatFunc) http.Handler {
	capacity := window
	if modelID == QwenID {
		capacity = qwenContext
	}
	return modelHandler(map[string]*endpoint{modelID: {generate: generate, slots: make(chan struct{}, concurrency), window: capacity}})
}

type endpoint struct {
	gpuDevice string
	gpuLayers int
	backend   string
	resident  bool
	quant     string
	sessions  *sessionPool
	generate  chatFunc
	slots     chan struct{}
	pending   chan struct{}
	wait      time.Duration
	batch     bool
	window    int
	close     func() error
}

// The routes and advertised list belong to the same immutable snapshot.
func modelHandler(routes map[string]*endpoint) http.Handler {
	mux := http.NewServeMux()
	models := make([]map[string]any, 0, len(routes))
	for _, id := range slices.Sorted(maps.Keys(routes)) {
		models = append(models, map[string]any{"id": id, "object": "model", "created": 0, "owned_by": "tingly-infer"})
	}
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"object": "list", "data": models})
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		status := make(map[string]any, len(routes))
		for id, e := range routes {
			status[id] = map[string]any{
				"backend": e.backend, "resident": e.resident, "quant": e.quant,
				"gpu_device": e.gpuDevice, "gpu_layers_requested": e.gpuLayers,
				"active": len(e.slots), "parallel": cap(e.slots), "waiting": len(e.pending),
				"queue": cap(e.pending), "cpu_batch": e.batch, "context": e.window,
			}
		}
		respond(w, 200, map[string]any{"status": "ready", "models": status})
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		fail := func(status int, msg string) {
			kind := "invalid_request_error"
			if status >= 500 {
				kind = "server_error"
			}
			if status == 429 {
				kind = "rate_limit_error"
			}
			respond(w, status, map[string]any{"error": map[string]string{"message": msg, "type": kind}})
		}
		var req ChatRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		d.DisallowUnknownFields()
		if err := d.Decode(&req); err != nil {
			fail(400, err.Error())
			return
		}
		if d.Decode(new(any)) != io.EOF {
			fail(400, "expected a single JSON object")
			return
		}
		modelID := req.Model
		target, ok := routes[modelID]
		if !ok {
			fail(404, "model unavailable, see /v1/models")
			return
		}
		if !req.Stream && req.StreamOptions != nil {
			fail(400, "stream_options requires stream=true")
			return
		}
		opt, err := req.Options()
		if err != nil {
			fail(400, err.Error())
			return
		}
		if err := target.acquire(r.Context()); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				fail(http.StatusGatewayTimeout, "request deadline exceeded")
				return
			}
			if errors.Is(err, errBusy) {
				w.Header().Set("Retry-After", "1")
				fail(429, err.Error())
			}
			return
		}
		defer func() { <-target.slots }()
		keep := false
		if key := r.Header.Get(sessionHeader); key != "" {
			if target.sessions == nil {
				fail(400, "session caching disabled")
				return
			}
			key, entry, err := target.sessions.take(key, r.Header.Get("Authorization"))
			if errors.Is(err, errStale) {
				fail(409, err.Error())
				return
			}
			if err != nil {
				fail(429, err.Error())
				return
			}
			defer func() { target.sessions.release(key, keep) }()
			opt.session = entry.session
			w.Header().Set(sessionHeader, key)
			w.Header().Set("Cache-Control", "no-store")
		}
		var stream *eventStream
		var emit func(string) error
		if req.Stream {
			stream = newEventStream(w, modelID)
			emit = stream.content
			opt.OnToolCall = stream.call
			opt.onFirstToken = stream.start
		}
		result, err := target.generate(r.Context(), req.Messages, opt, emit)
		if err != nil {
			w.Header().Del(sessionHeader)
			if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
				if stream != nil && stream.started {
					stream.failure()
				} else {
					fail(http.StatusGatewayTimeout, "request deadline exceeded")
				}
				return
			}
			if r.Context().Err() != nil {
				return
			}
			if stream != nil && stream.started {
				stream.failure()
				return
			}
			if errors.Is(err, errBackend) {
				fail(500, errBackend.Error())
				return
			}
			fail(400, err.Error())
			return
		}
		keep = true
		if stream != nil {
			stream.finish(result, req.StreamOptions != nil && req.StreamOptions.IncludeUsage)
			return
		}
		message := map[string]any{"role": "assistant", "content": result.Text}
		if len(result.ToolCalls) > 0 {
			message["tool_calls"] = result.ToolCalls
			if result.Text == "" {
				message["content"] = nil
			}
		}
		now := time.Now()
		respond(w, 200, map[string]any{
			"id": fmt.Sprintf("chatcmpl-%d", now.UnixNano()), "created": now.Unix(), "object": "chat.completion", "model": modelID,
			"choices": []any{map[string]any{"index": 0, "finish_reason": result.FinishReason, "message": message}},
			"usage":   usage(result),
		})
	})
	return mux
}

// Options applies the same limits and defaults for HTTP and native clients.
func (req ChatRequest) Options() (ChatOptions, error) {
	limit := 64
	if req.MaxTokens != nil {
		limit = *req.MaxTokens
	}
	if req.MaxCompletionTokens != nil {
		if req.MaxTokens != nil {
			return ChatOptions{}, errors.New("specify only one token limit")
		}
		limit = *req.MaxCompletionTokens
	}
	return ChatOptions{Tools: req.Tools, ToolChoice: req.ToolChoice, ParallelToolCalls: req.ParallelToolCalls, EnableThinking: req.EnableThinking, MaxTokens: limit, Temperature: req.Temperature, TopP: req.TopP, Seed: req.Seed}, nil
}
