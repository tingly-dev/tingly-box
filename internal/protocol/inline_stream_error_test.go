package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/tidwall/gjson"
)

// newInlineStreamError mirrors the *openaistream.StreamError the OpenAI SDK
// builds when an SSE event's data has a top-level "error" member.
func newInlineStreamError(data string) *openaistream.StreamError {
	inner := gjson.Get(data, "error").String()
	return &openaistream.StreamError{
		Message: fmt.Sprintf("received error while streaming: %s", inner),
		Event:   openaistream.Event{Type: "", Data: []byte(data)},
	}
}

func TestNormalizeInlineStreamError_StatusAndMessage(t *testing.T) {
	nested := `Failed to create stream: inference request failed: failed to generate stream from OpenRouter: failed to invoke model 'thinkingmachines/inkling-small:free' with streaming: request failed with status 429: {"error":{"message":"Rate limit exceeded: Daily limit reached for thinkingmachines/inkling-small:free via Thinking Machines.","code":429,"type":"rate_limit_error"}}`
	cases := []struct {
		name        string
		data        string
		wantStatus  int
		wantMessage string
		wantType    string
		wantCode    string
	}{
		{
			name:        "numeric error code",
			data:        `{"error":{"code":429,"message":"Rate limit exceeded: slow down","type":"rate_limit_error"}}`,
			wantStatus:  http.StatusTooManyRequests,
			wantMessage: "Rate limit exceeded: slow down",
			wantType:    "rate_limit_error",
			wantCode:    "429",
		},
		{
			name:        "status embedded in provider message",
			data:        `{"error":{"code":"stream_initialization_failed","message":` + mustJSONString(nested) + `,"type":"stream_error"}}`,
			wantStatus:  http.StatusTooManyRequests,
			wantMessage: "Rate limit exceeded: Daily limit reached",
			wantType:    "stream_error",
			wantCode:    "stream_initialization_failed",
		},
		{
			name:        "numeric status field",
			data:        `{"error":{"status":503,"message":"upstream unavailable"}}`,
			wantStatus:  http.StatusServiceUnavailable,
			wantMessage: "upstream unavailable",
		},
		{
			name:        "status code in message text",
			data:        `{"error":{"message":"upstream answered HTTP/1.1 502 Bad Gateway"}}`,
			wantStatus:  http.StatusBadGateway,
			wantMessage: "HTTP/1.1 502 Bad Gateway",
		},
		{
			name:        "error type without numeric status",
			data:        `{"error":{"type":"authentication_error","message":"Invalid API key provided"}}`,
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "Invalid API key provided",
			wantType:    "authentication_error",
		},
		{
			name:        "error code name without numeric status",
			data:        `{"error":{"code":"invalid_request_error","message":"model is required","type":"invalid_request_error"}}`,
			wantStatus:  http.StatusBadRequest,
			wantMessage: "model is required",
			wantType:    "invalid_request_error",
			wantCode:    "invalid_request_error",
		},
		{
			name:        "message only keeps generic failure status",
			data:        `{"error":{"message":"provider failed"}}`,
			wantStatus:  http.StatusInternalServerError,
			wantMessage: "provider failed",
		},
		{
			name:        "error string form",
			data:        `{"error":"Rate limit exceeded, status 429"}`,
			wantStatus:  http.StatusTooManyRequests,
			wantMessage: "Rate limit exceeded, status 429",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := NormalizeInlineStreamError(newInlineStreamError(tc.data))
			if err == nil {
				t.Fatal("NormalizeInlineStreamError() = nil, want typed upstream error")
			}

			var apiErr *openai.Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("errors.As(*openai.Error) failed for %T", err)
			}
			if apiErr.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", apiErr.StatusCode, tc.wantStatus)
			}
			if apiErr.Type != tc.wantType {
				t.Errorf("type = %q, want %q", apiErr.Type, tc.wantType)
			}
			if apiErr.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", apiErr.Code, tc.wantCode)
			}
			if !strings.Contains(apiErr.Message, tc.wantMessage) {
				t.Errorf("message = %q, want it to contain %q", apiErr.Message, tc.wantMessage)
			}

			failure := ClassifyUpstreamFailure(err, http.StatusInternalServerError)
			if failure.Status != tc.wantStatus {
				t.Errorf("ClassifyUpstreamFailure().Status = %d, want %d", failure.Status, tc.wantStatus)
			}
			if !strings.Contains(failure.Message, fmt.Sprintf("%d", tc.wantStatus)) ||
				!strings.Contains(failure.Message, tc.wantMessage) {
				t.Errorf("ClassifyUpstreamFailure().Message = %q, want status and %q", failure.Message, tc.wantMessage)
			}
			if tc.wantType != "" && !strings.Contains(failure.Message, "type="+tc.wantType) {
				t.Errorf("ClassifyUpstreamFailure().Message = %q, want type=%s", failure.Message, tc.wantType)
			}
			// Usage error_code keeps the provider's detail (and the status).
			if !strings.Contains(err.Error(), tc.wantMessage) {
				t.Errorf("Error() = %q, want it to retain %q", err.Error(), tc.wantMessage)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("%d", tc.wantStatus)) {
				t.Errorf("Error() = %q, want it to contain status %d", err.Error(), tc.wantStatus)
			}
		})
	}
}

func TestNormalizeInlineStreamError_PassThrough(t *testing.T) {
	if err := NormalizeInlineStreamError(nil); err != nil {
		t.Errorf("nil error normalized to %v", err)
	}

	plain := errors.New("plain failure")
	if got := NormalizeInlineStreamError(plain); got != plain {
		t.Errorf("plain error rewritten to %v", got)
	}

	canceled := fmt.Errorf("read: %w", context.Canceled)
	if got := NormalizeInlineStreamError(canceled); got != canceled {
		t.Errorf("canceled stream rewritten to %v", got)
	}

	// An SSE error without any readable error object keeps the SDK's error.
	empty := newInlineStreamError(`{"error":null}`)
	if got := NormalizeInlineStreamError(empty); got != error(empty) {
		t.Errorf("empty in-stream error rewritten to %v", got)
	}
}

func mustJSONString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestInlineChatEventError(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantStatus int
		wantMsg    string
		wantNil    bool
	}{
		{
			name:       "flat stream_error event",
			raw:        `{"type":"stream_error","code":429,"message":"Rate limit exceeded: flat"}`,
			wantStatus: http.StatusTooManyRequests,
			wantMsg:    "Rate limit exceeded: flat",
		},
		{
			name:       "flat error event with type error",
			raw:        `{"type":"error","message":"upstream failed","code":"server_error"}`,
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "upstream failed",
		},
		{
			name:       "typeless error payload without choices",
			raw:        `{"code":503,"message":"upstream overloaded"}`,
			wantStatus: http.StatusServiceUnavailable,
			wantMsg:    "upstream overloaded",
		},
		{
			name:    "content chunk",
			raw:     `{"id":"chatcmpl-1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
			wantNil: true,
		},
		{
			name:    "usage-only chunk",
			raw:     `{"id":"chatcmpl-1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":2}}`,
			wantNil: true,
		},
		{
			name:    "empty object",
			raw:     `{}`,
			wantNil: true,
		},
		{
			name:    "not an object",
			raw:     `[1,2,3]`,
			wantNil: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := InlineChatEventError(tc.raw)
			if tc.wantNil {
				if err != nil {
					t.Fatalf("InlineChatEventError() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("InlineChatEventError() = nil, want typed upstream error")
			}
			var apiErr *openai.Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("errors.As(*openai.Error) failed for %T", err)
			}
			if apiErr.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", apiErr.StatusCode, tc.wantStatus)
			}
			if apiErr.Message != tc.wantMsg {
				t.Errorf("message = %q, want %q", apiErr.Message, tc.wantMsg)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("Error() = %q, want it to retain %q", err.Error(), tc.wantMsg)
			}
		})
	}
}
