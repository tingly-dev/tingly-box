package protocol

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/openai/openai-go/v4"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/tidwall/gjson"
)

// NormalizeInlineStreamError converts the error the OpenAI SDK raises for an
// upstream error object delivered inside an HTTP 200 SSE stream — e.g.
//
//	data: {"error":{"code":429,"message":"Rate limit exceeded"}}
//
// — into a typed upstream error. The SDK stops such a stream with an
// *ssestream.StreamError that carries no HTTP status and whose text is the raw
// JSON object, so ClassifyUpstreamFailure fell back to a generic 500 and lost
// the provider's status and message (#2052).
//
// The returned error unwraps to an *openai.Error holding the status, type,
// code and message read from the in-stream error object, so
// ClassifyUpstreamFailure, UpstreamMessage, failover retryability and health
// classification treat it like an HTTP-level provider error. Its Error() text
// keeps the SDK's original upstream message — prefixed with the derived
// status — because usage records store that text as the error code.
//
// Errors other than *ssestream.StreamError are returned unchanged.
func NormalizeInlineStreamError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	var streamErr *openaistream.StreamError
	if !errors.As(err, &streamErr) {
		return err
	}
	apiErr := apiErrorFromStreamError(streamErr)
	if apiErr == nil {
		return err
	}
	return &inlineStreamError{api: apiErr, raw: streamErr}
}

// InlineChatEventError converts an in-band error event the OpenAI SDK decoded
// as an ordinary Chat chunk into a typed upstream error. Relays that send a
// flat event — data: {"type":"stream_error","code":429,"message":"..."} —
// without the {"error":...} wrapper do not trip the SDK's error detection, so
// the event decodes as an empty chunk and would otherwise be dropped.
// Returns nil when rawJSON is not an in-band error event.
func InlineChatEventError(rawJSON string) error {
	node := gjson.Parse(rawJSON)
	if !node.IsObject() {
		return nil
	}
	isErrorEvent := node.Get("type").String() == "stream_error" || node.Get("type").String() == "error"
	if !isErrorEvent {
		// An error payload without the type discriminator: no choices array,
		// but a message/code pair.
		isErrorEvent = !node.Get("choices").Exists() && node.Get("message").Exists() && node.Get("code").Exists()
	}
	if !isErrorEvent {
		return nil
	}
	apiErr := apiErrorFromInlineObject(node, "")
	if apiErr == nil {
		return nil
	}
	return &inlineStreamError{api: apiErr, raw: &openaistream.StreamError{
		Message: "received error while streaming: " + rawJSON,
		Event:   openaistream.Event{Data: []byte(rawJSON)},
	}}
}

// inlineStreamError is an upstream error found inside a 200 SSE stream: api is
// what the classifiers read (via Unwrap); raw keeps the SDK's original text.
type inlineStreamError struct {
	api *openai.Error
	raw *openaistream.StreamError
}

func (e *inlineStreamError) Error() string {
	detail := ""
	if e.raw != nil && e.raw.Message != "" {
		detail = e.raw.Message
	} else if e.api != nil {
		detail = e.api.Message
	}
	if e.api != nil && e.api.StatusCode >= http.StatusBadRequest {
		prefix := fmt.Sprintf("upstream stream error: %d", e.api.StatusCode)
		if text := http.StatusText(e.api.StatusCode); text != "" {
			prefix += " " + text
		}
		if detail != "" {
			return prefix + ": " + detail
		}
		return prefix
	}
	if detail != "" {
		return "upstream stream error: " + detail
	}
	return "upstream stream error"
}

// Unwrap exposes the typed API error to errors.As consumers.
func (e *inlineStreamError) Unwrap() error { return e.api }

// apiErrorFromStreamError reads the upstream error object out of the stopped
// stream's event data. The SDK only produces a StreamError when the event
// data has an "error" member, so that member is either the error object or
// (some relays) the error text itself.
func apiErrorFromStreamError(streamErr *openaistream.StreamError) *openai.Error {
	if streamErr == nil {
		return nil
	}
	node := gjson.GetBytes(streamErr.Event.Data, "error")
	if node.IsObject() {
		return apiErrorFromInlineObject(node, streamErr.Message)
	}
	if node.Type == gjson.String {
		message := strings.TrimSpace(node.String())
		if message == "" {
			return nil
		}
		status := statusInInlineMessage(message)
		if status == 0 {
			status = http.StatusInternalServerError
		}
		return &openai.Error{StatusCode: status, Message: message}
	}
	return nil
}

func apiErrorFromInlineObject(node gjson.Result, fallbackMessage string) *openai.Error {
	message := strings.TrimSpace(node.Get("message").String())
	typ := node.Get("type").String()
	code := inlineErrorCode(node)
	status := inlineErrorStatus(node, message)
	if status == 0 {
		status = statusFromErrorName(typ, code)
	}
	if message == "" && typ == "" && code == "" && status == 0 {
		return nil
	}
	if status == 0 {
		status = http.StatusInternalServerError
	}
	if message == "" && fallbackMessage != "" {
		message = fallbackMessage
	}
	return &openai.Error{
		StatusCode: status,
		Message:    message,
		Type:       typ,
		Code:       code,
	}
}

// inlineErrorCode returns the object's "code" as text whether the relay sent a
// number (e.g. OpenRouter's "code":429) or a string ("rate_limit_exceeded").
func inlineErrorCode(node gjson.Result) string {
	code := node.Get("code")
	if !code.Exists() {
		return ""
	}
	switch code.Type {
	case gjson.Number:
		return code.Raw
	case gjson.String:
		return code.String()
	}
	return ""
}

// inlineErrorStatus derives the HTTP status the in-stream error object stands
// for: an explicit numeric status field first, then a status embedded in the
// provider's message.
func inlineErrorStatus(node gjson.Result, message string) int {
	for _, key := range []string{"code", "status", "status_code", "statusCode"} {
		if v := node.Get(key); v.Exists() {
			if status, ok := httpStatusValue(v); ok {
				return status
			}
		}
	}
	return statusInInlineMessage(message)
}

func httpStatusValue(v gjson.Result) (int, bool) {
	var n int
	switch v.Type {
	case gjson.Number:
		n = int(v.Int())
	case gjson.String:
		parsed, err := strconv.Atoi(strings.TrimSpace(v.String()))
		if err != nil {
			return 0, false
		}
		n = parsed
	default:
		return 0, false
	}
	if n >= 400 && n <= 599 {
		return n, true
	}
	return 0, false
}

var inlineStatusPatterns = []*regexp.Regexp{
	// "request failed with status 429", "status code: 429", "status_code=429"
	regexp.MustCompile(`(?i)\bstatus(?:[\s_-]*code)?\s*[:=]?\s*([45]\d{2})\b`),
	// HTTP status line: "HTTP/1.1 429", "HTTP 503"
	regexp.MustCompile(`(?i)\bHTTP(?:/[\d.]+)?\s+([45]\d{2})\b`),
	// Nested JSON error object: {"code":429} or "status":429
	regexp.MustCompile(`"(?:code|status)"\s*:\s*([45]\d{2})\b`),
}

// statusInInlineMessage extracts a status a relay embedded in its error
// message (e.g. api.cline.bot's "request failed with status 429: {...}").
func statusInInlineMessage(message string) int {
	for _, re := range inlineStatusPatterns {
		if m := re.FindStringSubmatch(message); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return n
			}
		}
	}
	return 0
}

// statusFromErrorName maps standard OpenAI/Anthropic error names onto the
// HTTP status they accompany, for relays that send an error object in-stream
// without a numeric status. Only unambiguous names are listed; anything else
// keeps the caller's fallback.
func statusFromErrorName(typ, code string) int {
	for _, name := range []string{code, typ} {
		switch strings.ToLower(name) {
		case "rate_limit_exceeded", "rate_limit_error", "insufficient_quota", "rate_limit":
			return http.StatusTooManyRequests
		case "authentication_error", "invalid_api_key":
			return http.StatusUnauthorized
		case "permission_error", "insufficient_permissions":
			return http.StatusForbidden
		case "not_found_error", "model_not_found":
			return http.StatusNotFound
		case "invalid_request_error", "context_length_exceeded", "invalid_request":
			return http.StatusBadRequest
		case "overloaded_error", "overloaded":
			return http.StatusServiceUnavailable
		}
	}
	return 0
}
