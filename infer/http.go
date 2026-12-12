package infer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type chatRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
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
	mux := http.NewServeMux()
	slots := make(chan struct{}, concurrency)
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"id": modelID, "object": "model", "created": 0, "owned_by": "tingly-infer"}}})
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		fail := func(status int, msg string) {
			kind := "invalid_request_error"
			if status == 500 {
				kind = "server_error"
			}
			if status == 429 {
				kind = "rate_limit_error"
			}
			respond(w, status, map[string]any{"error": map[string]string{"message": msg, "type": kind}})
		}
		var req chatRequest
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
		if req.Model != modelID {
			fail(404, "available model: "+modelID)
			return
		}
		if req.Stream || req.Temperature != 0 || len(req.Messages) != 1 || req.Messages[0].Role != "user" {
			fail(400, "expected one user message, stream=false and temperature=0")
			return
		}
		limit := 64
		if req.MaxTokens != nil {
			limit = *req.MaxTokens
		}
		if req.MaxCompletionTokens != nil {
			if req.MaxTokens != nil {
				fail(400, "specify only one token limit")
				return
			}
			limit = *req.MaxCompletionTokens
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail(429, "inference busy")
			return
		}
		result, err := generate(r.Context(), req.Messages[0].Content, limit)
		if err != nil {
			if errors.Is(err, errBackend) {
				fail(500, errBackend.Error())
				return
			}
			if r.Context().Err() == nil {
				fail(400, err.Error())
			}
			return
		}
		now := time.Now()
		respond(w, 200, map[string]any{
			"id": fmt.Sprintf("chatcmpl-%d", now.UnixNano()), "created": now.Unix(), "object": "chat.completion", "model": modelID,
			"choices": []any{map[string]any{"index": 0, "finish_reason": result.FinishReason, "message": map[string]string{"role": "assistant", "content": result.Text}}},
			"usage":   map[string]int{"prompt_tokens": result.PromptTokens, "completion_tokens": result.CompletionTokens, "total_tokens": result.PromptTokens + result.CompletionTokens},
		})
	})
	return mux
}
