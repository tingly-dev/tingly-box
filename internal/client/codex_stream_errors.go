package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// A Codex policy rejection may arrive after HTTP 200. Keep the error for
// usage and non-stream assembly. Streaming clients also need a terminal
// response.failed once the HTTP status can no longer be changed.
type codexPolicyStream struct {
	*ssestream.Stream[responses.ResponseStreamEventUnion]
	streaming, emitFailure bool
	id, model              string
	created, nextSeq       int64
	failed                 *responses.ResponseStreamEventUnion
	block                  *codexPolicyBlockError
}

func (c *CodexClient) codexStream(ctx context.Context, req responses.ResponseNewParams, streaming bool) *ssestream.Stream[responses.ResponseStreamEventUnion] {
	// Codex CLI displays the entire gateway HTTP 400 envelope. It can read
	// response.failed directly, even before response.created. Keep the
	// original HTTP status handling for other clients.
	ua := typ.GetClientUserAgent(ctx)
	cli := strings.HasPrefix(ua, "codex_exec/") || strings.HasPrefix(ua, "codex_cli_rs/")
	s := &codexPolicyStream{
		Stream:    c.OpenAIClient.ResponsesNewStreaming(ctx, req),
		streaming: streaming, emitFailure: cli, model: string(req.Model),
	}
	return ssestream.NewStreamWithBetaIterator[responses.ResponseStreamEventUnion](s, nil)
}

func (s *codexPolicyStream) Current() responses.ResponseStreamEventUnion {
	if s.failed != nil {
		return *s.failed
	}
	return s.Stream.Current()
}

func (s *codexPolicyStream) Next() bool {
	if s.block != nil {
		return false
	}
	var code, message string
	if s.Stream.Next() {
		event := s.Stream.Current()
		if event.Type != "error" {
			s.emitFailure = true
			s.nextSeq = event.SequenceNumber + 1
			if event.Response.ID != "" {
				s.id = event.Response.ID
				s.created = int64(event.Response.CreatedAt)
			}
			return true
		}
		code, message = event.Code, event.Message
	} else {
		// The SDK stops on nested error objects but yields flat error events.
		var se *ssestream.StreamError
		if !errors.As(s.Stream.Err(), &se) {
			return false
		}
		e := gjson.GetBytes(se.Event.Data, "error")
		code, message = e.Get("code").String(), e.Get("message").String()
	}
	if !protocol.IsCodexPolicyCode(code) {
		return s.Stream.Err() == nil
	}
	s.block = &codexPolicyBlockError{api: &openai.Error{Code: code, Message: message, StatusCode: http.StatusBadRequest}}
	if !s.streaming || !s.emitFailure {
		return false
	}
	if s.id == "" {
		s.id = ids.Response()
	}
	if s.created == 0 {
		s.created = time.Now().Unix()
	}
	raw, err := json.Marshal(map[string]any{
		"type": "response.failed", "sequence_number": s.nextSeq,
		"response": map[string]any{
			"id": s.id, "object": "response", "created_at": s.created, "model": s.model,
			"status": "failed", "output": []any{},
			"error": map[string]string{"code": code, "message": message},
		},
	})
	var event responses.ResponseStreamEventUnion
	if err != nil || event.UnmarshalJSON(raw) != nil {
		return false
	}
	s.failed = &event
	return true
}

func (s *codexPolicyStream) Err() error {
	if s.block != nil {
		return s.block
	}
	return s.Stream.Err()
}

// Keep the upstream message out of the usage record.
type codexPolicyBlockError struct{ api *openai.Error }

func (e *codexPolicyBlockError) Error() string {
	return e.api.Error() + " (code=" + e.api.Code + ", in-stream)"
}
func (e *codexPolicyBlockError) Unwrap() error { return e.api }
