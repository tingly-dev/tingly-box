package servertest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

// TestLocalInferenceGateway goes through the production router, model-token
// middleware, alias resolution and provider transport with a real authenticated worker.
func TestLocalInferenceGateway(t *testing.T) {
	if os.Getenv("TINGLY_INFER_LIVE") != "1" {
		t.Skip("start Qwen2.5 as documented in infer/README.md")
	}
	ts := NewTestServer(t)
	defer ts.server.Cancel()()
	const alias = "local-chat"
	spec := usecase.LocalInference{Port: 18191, Alias: alias, Model: "qwen2.5-0.5b-instruct", Backend: os.Getenv("TINGLY_TEST_BACKEND"), Quant: os.Getenv("TINGLY_TEST_QUANT")}
	status, err := spec.Connect(t.Context(), ts.appConfig.GetGlobalConfig(), "local")
	require.NoError(t, err)
	t.Logf("connected backend=%s quant=%s", status.Backend, status.Quant)
	token := ts.appConfig.GetGlobalConfig().GetModelToken()
	gateway := httptest.NewServer(ts.ginEngine)
	defer gateway.Close()
	client := gateway.Client()
	client.Timeout = 90 * time.Second
	type reply struct {
		code   int
		header http.Header
		body   string
	}
	call := func(key string, stream bool) reply {
		body := CreateTestChatRequest(alias, []map[string]string{{"role": "user", "content": "中国的首都是哪里？请简短回答。"}})
		body["stream"] = stream
		if stream {
			body["stream_options"] = map[string]bool{"include_usage": true}
		}
		body["max_tokens"] = 32
		req, err := http.NewRequestWithContext(t.Context(), "POST", gateway.URL+"/tingly/openai/v1/chat/completions", CreateJSONBody(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return reply{resp.StatusCode, resp.Header, string(data)}
	}
	require.Equal(t, http.StatusUnauthorized, call("invalid", false).code)
	full := call(token, false)
	require.Equal(t, 200, full.code, full.body)
	var response struct {
		Choices []struct{ Message struct{ Content string } }
		Usage   struct {
			Total int `json:"total_tokens"`
		}
	}
	require.NoError(t, json.Unmarshal([]byte(full.body), &response))
	require.Len(t, response.Choices, 1)
	require.Contains(t, response.Choices[0].Message.Content, "北京")
	require.Positive(t, response.Usage.Total)
	stream := call(token, true)
	require.Equal(t, 200, stream.code, stream.body)
	require.Contains(t, stream.header.Get("Content-Type"), "text/event-stream")
	var text strings.Builder
	var totals []int
	var done bool
	for line := range strings.SplitSeq(stream.body, "\n") {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Usage *struct {
				Total int `json:"total_tokens"`
			}
			Choices []struct{ Delta struct{ Content string } }
		}
		require.NoError(t, json.Unmarshal([]byte(data), &chunk))
		if chunk.Usage != nil {
			totals = append(totals, chunk.Usage.Total)
		}
		for _, choice := range chunk.Choices {
			text.WriteString(choice.Delta.Content)
		}
	}
	require.True(t, done)
	require.Equal(t, []int{response.Usage.Total}, totals)
	require.Equal(t, response.Choices[0].Message.Content, text.String())
}
