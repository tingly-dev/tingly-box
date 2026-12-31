package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	openaioption "github.com/openai/openai-go/v4/option"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// inlineErrorChatUpstream serves sseBody as an HTTP 200 text/event-stream
// response — the transport-level success under which OpenAI-compatible relays
// report failures in-band — and returns the SDK stream the gateway would hold.
func inlineErrorChatUpstream(t *testing.T, sseBody string) *openaistream.Stream[openai.ChatCompletionChunk] {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sseBody))
	}))
	t.Cleanup(upstream.Close)

	client := openai.NewClient(
		openaioption.WithAPIKey("test-key"),
		openaioption.WithBaseURL(upstream.URL+"/v1/"),
		openaioption.WithUnsafeAllowHTTP(),
		openaioption.WithMaxRetries(0),
	)
	return client.Chat.Completions.NewStreaming(context.Background(), openai.ChatCompletionNewParams{
		Model:    "test-model",
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
	})
}

func newInlineErrorHandleContext(t *testing.T) (*gin.Context, *closeNotifyRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return c, w
}

// inlineErrorSSE encodes an upstream SSE error event, the shape
// `data: {"error":{...}}` that relays like api.cline.bot emit inside a 200
// stream (see #2052).
func inlineErrorSSE(t *testing.T, errObject map[string]any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"error": errObject})
	require.NoError(t, err)
	return "data: " + string(data) + "\n\n"
}

// TestHandleOpenAIChatStream_InlineErrorAtStartSurfacesUpstreamStatus covers
// the failing scenario from #2052: the upstream answers HTTP 200 and puts an
// error object in the SSE body before any chunk. The gateway must answer the
// client with the upstream's status and message instead of a generic 500,
// and the error returned for usage tracking must keep the upstream detail.
func TestHandleOpenAIChatStream_InlineErrorAtStartSurfacesUpstreamStatus(t *testing.T) {
	nestedMessage := `Failed to create stream: inference request failed: failed to generate stream from OpenRouter: failed to invoke model 'thinkingmachines/inkling-small:free' with streaming: request failed with status 429: {"error":{"message":"Rate limit exceeded: Daily limit reached for thinkingmachines/inkling-small:free via Thinking Machines.","code":429,"type":"rate_limit_error"}}`
	cases := []struct {
		name        string
		errObject   map[string]any
		wantStatus  int
		wantMessage string
		wantType    string
		wantCode    string
	}{
		{
			name:        "numeric error code 429",
			errObject:   map[string]any{"code": 429, "message": "Rate limit exceeded: slow down", "type": "stream_error"},
			wantStatus:  http.StatusTooManyRequests,
			wantMessage: "Rate limit exceeded: slow down",
			wantType:    "stream_error",
			wantCode:    "429",
		},
		{
			name:        "stream_initialization_failed wrapping a 429",
			errObject:   map[string]any{"code": "stream_initialization_failed", "message": nestedMessage, "type": "stream_error"},
			wantStatus:  http.StatusTooManyRequests,
			wantMessage: "Rate limit exceeded: Daily limit reached",
			wantType:    "stream_error",
			wantCode:    "stream_initialization_failed",
		},
		{
			name:        "server error status 503",
			errObject:   map[string]any{"code": 503, "message": "upstream overloaded", "type": "server_error"},
			wantStatus:  http.StatusServiceUnavailable,
			wantMessage: "upstream overloaded",
			wantType:    "server_error",
			wantCode:    "503",
		},
		{
			name:        "auth error type without numeric status",
			errObject:   map[string]any{"message": "Invalid API key provided", "type": "authentication_error"},
			wantStatus:  http.StatusUnauthorized,
			wantMessage: "Invalid API key provided",
			wantType:    "authentication_error",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream := inlineErrorChatUpstream(t, inlineErrorSSE(t, tc.errObject))
			c, w := newInlineErrorHandleContext(t)

			usage, err := HandleOpenAIChatStream(protocol.NewHandleContext(c, "test-model"), stream)
			require.Error(t, err)
			require.NotNil(t, usage)

			// Client-facing status: the upstream's real status, not a generic 500.
			require.Equal(t, tc.wantStatus, w.Code, "response body: %s", w.Body.String())
			var body struct {
				Error struct {
					Message string `json:"message"`
					Type    string `json:"type"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), "body: %s", w.Body.String())
			assert.Contains(t, body.Error.Message, fmt.Sprintf("%d", tc.wantStatus))
			assert.Contains(t, body.Error.Message, tc.wantMessage)
			assert.Contains(t, body.Error.Message, "type="+tc.wantType)
			if tc.wantCode != "" {
				assert.Contains(t, body.Error.Message, "code="+tc.wantCode)
			}

			// Usage error classification: the returned error carries the typed
			// upstream status (failover retryability) and keeps the detail that
			// usage_records.error_code stores.
			assert.Equal(t, tc.wantStatus, protocol.UpstreamStatus(err, 0))
			assert.Contains(t, protocol.UpstreamMessage(err), tc.wantMessage)
			assert.Contains(t, err.Error(), tc.wantMessage)
			assert.Contains(t, err.Error(), fmt.Sprintf("%d", tc.wantStatus))
		})
	}
}

// TestHandleOpenAIChatStream_InlineErrorMidStreamSurfacesUpstreamError covers a
// relay that forwards some content and then injects an error object. The HTTP
// status is already 200 by then, so the terminal SSE error chunk must carry the
// upstream status and message instead of the raw SDK text with generic
// stream_failed metadata.
func TestHandleOpenAIChatStream_InlineErrorMidStreamSurfacesUpstreamError(t *testing.T) {
	contentChunk := `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1000,"model":"test-model","choices":[{"index":0,"delta":{"content":"partial answer"},"finish_reason":null}]}`
	sse := "data: " + contentChunk + "\n\n" +
		inlineErrorSSE(t, map[string]any{"code": 429, "message": "Rate limit exceeded: mid-stream", "type": "rate_limit_error"})
	stream := inlineErrorChatUpstream(t, sse)
	c, w := newInlineErrorHandleContext(t)

	_, err := HandleOpenAIChatStream(protocol.NewHandleContext(c, "test-model"), stream)
	require.Error(t, err)

	// Headers were committed by the first chunk, so the failure travels in-band.
	require.Equal(t, http.StatusOK, w.Code)
	raw := w.Body.String()
	assert.Contains(t, raw, `"content":"partial answer"`)
	assert.NotContains(t, raw, "[DONE]")

	errObj := firstChatStreamErrorChunk(t, raw)
	message, _ := errObj["message"].(string)
	assert.Contains(t, message, "429")
	assert.Contains(t, message, "Rate limit exceeded: mid-stream")
	assert.Equal(t, "rate_limit_error", errObj["type"])
	assert.Equal(t, "429", errObj["code"])

	assert.Equal(t, http.StatusTooManyRequests, protocol.UpstreamStatus(err, 0))
	assert.Contains(t, err.Error(), "Rate limit exceeded: mid-stream")
}

// firstChatStreamErrorChunk returns the OpenAI error object of the first SSE
// error chunk in body, failing the test when the stream carries none.
func firstChatStreamErrorChunk(t *testing.T, body string) map[string]any {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		rawErr, ok := chunk["error"]
		if !ok {
			continue
		}
		var errObj map[string]any
		require.NoError(t, json.Unmarshal(rawErr, &errObj))
		return errObj
	}
	t.Fatalf("no OpenAI error chunk in stream:\n%s", body)
	return nil
}

// TestHandleOpenAIChatStream_FlatStreamErrorEventSurfacesUpstreamError covers
// a relay that sends a stream_error event without the {"error":...} wrapper.
// The OpenAI SDK only stops on a top-level "error" member, so without handling
// it the event decodes as an empty chunk and the failure is dropped.
func TestHandleOpenAIChatStream_FlatStreamErrorEventSurfacesUpstreamError(t *testing.T) {
	const contentChunk = `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1000,"model":"test-model","choices":[{"index":0,"delta":{"content":"partial answer"},"finish_reason":null}]}`
	flatError := `data: {"type":"stream_error","code":429,"message":"Rate limit exceeded: flat event"}` + "\n\n"

	t.Run("at start", func(t *testing.T) {
		stream := inlineErrorChatUpstream(t, flatError)
		c, w := newInlineErrorHandleContext(t)

		_, err := HandleOpenAIChatStream(protocol.NewHandleContext(c, "test-model"), stream)
		require.Error(t, err)
		require.Equal(t, http.StatusTooManyRequests, w.Code, "response body: %s", w.Body.String())
		assert.Contains(t, w.Body.String(), "Rate limit exceeded: flat event")
		assert.Equal(t, http.StatusTooManyRequests, protocol.UpstreamStatus(err, 0))
		assert.Contains(t, err.Error(), "Rate limit exceeded: flat event")
	})

	t.Run("mid stream", func(t *testing.T) {
		stream := inlineErrorChatUpstream(t, "data: "+contentChunk+"\n\n"+flatError)
		c, w := newInlineErrorHandleContext(t)

		_, err := HandleOpenAIChatStream(protocol.NewHandleContext(c, "test-model"), stream)
		require.Error(t, err)
		require.Equal(t, http.StatusOK, w.Code)
		raw := w.Body.String()
		assert.Contains(t, raw, `"content":"partial answer"`)
		assert.NotContains(t, raw, "[DONE]")

		errObj := firstChatStreamErrorChunk(t, raw)
		message, _ := errObj["message"].(string)
		assert.Contains(t, message, "429")
		assert.Contains(t, message, "Rate limit exceeded: flat event")
		assert.Equal(t, "stream_error", errObj["type"])
		assert.Equal(t, "429", errObj["code"])
		assert.Equal(t, http.StatusTooManyRequests, protocol.UpstreamStatus(err, 0))
	})
}
