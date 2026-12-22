package protocoltest

// duo_usage_mock.go is the "real provider" at the end of a usage chain
// (duo_usage.go): a parent-side loopback server that speaks OpenAI Chat
// Completions, OpenAI Responses and Anthropic Messages, streaming and not,
// and always reports the same prompt-cache usage — cache reads AND cache
// writes — in each protocol's own wire shape. Like duoWebFixture it runs in
// the parent and is never measured.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/tidwall/gjson"
)

// The usage every mock reply reports. Each protocol carries it in its own
// shape: OpenAI prompt/input totals include the cached and written tokens,
// Anthropic input_tokens counts only the uncached rest.
const (
	DuoUsageUncached   = 120  // prompt tokens neither read from nor written to the cache
	DuoUsageCacheRead  = 2048 // cache hits
	DuoUsageCacheWrite = 320  // tokens written to the cache
	DuoUsageOutput     = 64
)

// duoUsageMockText is the reply text of every mock answer.
const duoUsageMockText = "duo usage chain reply"

// duoUsageMock serves the three provider protocols under /v1.
type duoUsageMock struct {
	srv *httptest.Server

	mu       sync.Mutex
	requests []duoUsageMockRequest
}

// duoUsageMockRequest is what the mock saw of one request, for diagnostics.
type duoUsageMockRequest struct {
	Path         string
	Stream       bool
	IncludeUsage bool // Chat only: stream_options.include_usage
}

func newDuoUsageMock() *duoUsageMock {
	m := &duoUsageMock{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", m.chat)
	mux.HandleFunc("/v1/responses", m.responses)
	mux.HandleFunc("/v1/messages", m.messages)
	m.srv = httptest.NewServer(mux)
	return m
}

func (m *duoUsageMock) URL() string { return m.srv.URL }

func (m *duoUsageMock) Close() { m.srv.Close() }

// Requests returns the requests seen so far.
func (m *duoUsageMock) Requests() []duoUsageMockRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]duoUsageMockRequest(nil), m.requests...)
}

func (m *duoUsageMock) read(r *http.Request) (gjson.Result, duoUsageMockRequest) {
	body, _ := io.ReadAll(r.Body)
	req := gjson.ParseBytes(body)
	seen := duoUsageMockRequest{
		Path:         r.URL.Path,
		Stream:       req.Get("stream").Bool(),
		IncludeUsage: req.Get("stream_options.include_usage").Bool(),
	}
	m.mu.Lock()
	m.requests = append(m.requests, seen)
	m.mu.Unlock()
	return req, seen
}

// ─── OpenAI Chat Completions ─────────────────────────────────────────────────

func duoUsageChatUsage() map[string]any {
	prompt := DuoUsageUncached + DuoUsageCacheRead + DuoUsageCacheWrite
	return map[string]any{
		"prompt_tokens":     prompt,
		"completion_tokens": DuoUsageOutput,
		"total_tokens":      prompt + DuoUsageOutput,
		"prompt_tokens_details": map[string]any{
			"cached_tokens":      DuoUsageCacheRead,
			"cache_write_tokens": DuoUsageCacheWrite,
		},
	}
}

func (m *duoUsageMock) chat(w http.ResponseWriter, r *http.Request) {
	req, seen := m.read(r)
	model := req.Get("model").String()
	if !seen.Stream {
		duoWriteJSON(w, map[string]any{
			"id": "chatcmpl-duo-usage", "object": "chat.completion", "created": 1, "model": model,
			"choices": []any{map[string]any{
				"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": duoUsageMockText},
			}},
			"usage": duoUsageChatUsage(),
		})
		return
	}
	sse := newDuoSSEWriter(w)
	chunk := func(choices []any, usage any) map[string]any {
		return map[string]any{
			"id": "chatcmpl-duo-usage", "object": "chat.completion.chunk", "created": 1, "model": model,
			"choices": choices, "usage": usage,
		}
	}
	sse.data(chunk([]any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": duoUsageMockText}}}, nil))
	sse.data(chunk([]any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}, nil))
	// Like OpenAI: usage arrives in a final choice-less chunk, and only when
	// the client asked for it.
	if seen.IncludeUsage {
		sse.data(chunk([]any{}, duoUsageChatUsage()))
	}
	sse.raw("data: [DONE]\n\n")
}

// ─── OpenAI Responses ────────────────────────────────────────────────────────

func (m *duoUsageMock) responses(w http.ResponseWriter, r *http.Request) {
	req, seen := m.read(r)
	input := DuoUsageUncached + DuoUsageCacheRead + DuoUsageCacheWrite
	part := map[string]any{"type": "output_text", "text": duoUsageMockText, "annotations": []any{}}
	item := map[string]any{
		"type": "message", "id": "msg_duo_usage", "status": "completed", "role": "assistant",
		"content": []any{part},
	}
	resp := func(status string, output []any, usage any) map[string]any {
		return map[string]any{
			"id": "resp_duo_usage", "object": "response", "created_at": 1, "status": status,
			"model": req.Get("model").String(), "output": output, "usage": usage,
		}
	}
	usage := map[string]any{
		"input_tokens": input,
		"input_tokens_details": map[string]any{
			"cached_tokens":      DuoUsageCacheRead,
			"cache_write_tokens": DuoUsageCacheWrite,
		},
		"output_tokens":         DuoUsageOutput,
		"output_tokens_details": map[string]any{"reasoning_tokens": 0},
		"total_tokens":          input + DuoUsageOutput,
	}
	if !seen.Stream {
		duoWriteJSON(w, resp("completed", []any{item}, usage))
		return
	}
	sse := newDuoSSEWriter(w)
	seq := 0
	event := func(typ string, fields map[string]any) {
		fields["type"] = typ
		fields["sequence_number"] = seq
		seq++
		sse.event(typ, fields)
	}
	event("response.created", map[string]any{"response": resp("in_progress", []any{}, nil)})
	event("response.output_item.added", map[string]any{"output_index": 0, "item": map[string]any{
		"type": "message", "id": "msg_duo_usage", "status": "in_progress", "role": "assistant", "content": []any{},
	}})
	event("response.content_part.added", map[string]any{"item_id": "msg_duo_usage", "output_index": 0, "content_index": 0,
		"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})
	event("response.output_text.delta", map[string]any{"item_id": "msg_duo_usage", "output_index": 0, "content_index": 0, "delta": duoUsageMockText})
	event("response.output_text.done", map[string]any{"item_id": "msg_duo_usage", "output_index": 0, "content_index": 0, "text": duoUsageMockText})
	event("response.content_part.done", map[string]any{"item_id": "msg_duo_usage", "output_index": 0, "content_index": 0, "part": part})
	event("response.output_item.done", map[string]any{"output_index": 0, "item": item})
	event("response.completed", map[string]any{"response": resp("completed", []any{item}, usage)})
}

// ─── Anthropic Messages ──────────────────────────────────────────────────────

func (m *duoUsageMock) messages(w http.ResponseWriter, r *http.Request) {
	req, seen := m.read(r)
	model := req.Get("model").String()
	usage := map[string]any{
		"input_tokens":                DuoUsageUncached,
		"cache_read_input_tokens":     DuoUsageCacheRead,
		"cache_creation_input_tokens": DuoUsageCacheWrite,
		"output_tokens":               DuoUsageOutput,
	}
	if !seen.Stream {
		duoWriteJSON(w, map[string]any{
			"id": "msg_duo_usage", "type": "message", "role": "assistant", "model": model,
			"content":     []any{map[string]any{"type": "text", "text": duoUsageMockText}},
			"stop_reason": "end_turn", "stop_sequence": nil, "usage": usage,
		})
		return
	}
	// Classic Anthropic shape: message_start carries the input side (cache
	// included), message_delta only the final output count.
	startUsage := map[string]any{
		"input_tokens":                DuoUsageUncached,
		"cache_read_input_tokens":     DuoUsageCacheRead,
		"cache_creation_input_tokens": DuoUsageCacheWrite,
		"output_tokens":               1,
	}
	sse := newDuoSSEWriter(w)
	sse.event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_duo_usage", "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": startUsage,
	}})
	sse.event("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
		"content_block": map[string]any{"type": "text", "text": ""}})
	sse.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
		"delta": map[string]any{"type": "text_delta", "text": duoUsageMockText}})
	sse.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	sse.event("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": DuoUsageOutput}})
	sse.event("message_stop", map[string]any{"type": "message_stop"})
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func duoWriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type duoSSEWriter struct {
	w http.ResponseWriter
}

func newDuoSSEWriter(w http.ResponseWriter) *duoSSEWriter {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	return &duoSSEWriter{w: w}
}

func (s *duoSSEWriter) raw(frame string) {
	_, _ = io.WriteString(s.w, frame)
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *duoSSEWriter) data(v any) {
	b, _ := json.Marshal(v)
	s.raw(fmt.Sprintf("data: %s\n\n", b))
}

func (s *duoSSEWriter) event(name string, v any) {
	b, _ := json.Marshal(v)
	s.raw(fmt.Sprintf("event: %s\ndata: %s\n\n", name, b))
}
