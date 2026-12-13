package infer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func usage(r Result) map[string]any {
	details := map[string]int{"cached_tokens": r.CachedTokens}
	if r.CacheWriteTokens > 0 {
		details["cache_write_tokens"] = r.CacheWriteTokens
	}
	return map[string]any{"prompt_tokens_details": details, "prompt_tokens": r.PromptTokens, "completion_tokens": r.CompletionTokens, "total_tokens": r.PromptTokens + r.CompletionTokens}
}

// Delay the first event until input validation and prefill have succeeded.
// This leaves HTTP status codes available for a rejected request.
type eventStream struct {
	w         http.ResponseWriter
	id, model string
	created   int64
	started   bool
}

func newEventStream(w http.ResponseWriter, model string) *eventStream {
	now := time.Now()
	return &eventStream{w: w, model: model, id: fmt.Sprintf("chatcmpl-%d", now.UnixNano()), created: now.Unix()}
}

func (s *eventStream) send(data []byte) error {
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", data); err != nil {
		return err
	}
	return http.NewResponseController(s.w).Flush()
}

func (s *eventStream) chunk(delta any, reason any, counts map[string]any) error {
	choices := []any{}
	if counts == nil {
		choices = append(choices, map[string]any{"index": 0, "delta": delta, "finish_reason": reason})
	}
	frame := map[string]any{"object": "chat.completion.chunk", "model": s.model, "id": s.id, "created": s.created, "choices": choices}
	if counts != nil {
		frame["usage"] = counts
	}
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return s.send(data)
}

func (s *eventStream) start() error {
	if s.started {
		return nil
	}
	s.started = true
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.Header().Set("Cache-Control", "no-store")
	s.w.Header().Set("X-Accel-Buffering", "no")
	return s.chunk(map[string]string{"role": "assistant", "content": ""}, nil, nil)
}

func (s *eventStream) content(text string) error {
	if err := s.start(); err != nil {
		return err
	}
	return s.chunk(map[string]string{"content": text}, nil, nil)
}

func (s *eventStream) finish(result Result, includeUsage bool) {
	if s.start() != nil || s.chunk(map[string]string{}, result.FinishReason, nil) != nil {
		return
	}
	if includeUsage && s.chunk(nil, nil, usage(result)) != nil {
		return
	}
	s.send([]byte("[DONE]"))
}

func (s *eventStream) failure() {
	s.send([]byte(`{"error":{"type":"server_error","message":"inference interrupted"}}`))
}

// A call is a pair of deltas so clients can correlate arguments by index.
// Never split or expose unvalidated model syntax as assistant content.
func (s *eventStream) call(index int, call ToolCall) error {
	if err := s.start(); err != nil {
		return err
	}
	send := func(delta map[string]any) error {
		delta["index"] = index
		return s.chunk(map[string]any{"tool_calls": []any{delta}}, nil, nil)
	}
	if err := send(map[string]any{"id": call.ID, "type": "function", "function": map[string]string{"name": call.Function.Name, "arguments": ""}}); err != nil {
		return err
	}
	return send(map[string]any{"function": map[string]string{"arguments": call.Function.Arguments}})
}
