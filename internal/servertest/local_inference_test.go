package servertest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/appconfig"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/localinfer"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

// TestLocalInferenceLive drives the real gateway (auth, rule lookup, protocol
// pipeline, local client) against a small GGUF through tingly-infer.
//
// Set TINGLY_INFER_MODEL to a Qwen2.5-0.5B (or compatible) GGUF path.
// TINGLY_INFER_MODEL_ID defaults to "qwen2.5-0.5b"; TINGLY_INFER_LIB selects
// llama.cpp (with TINGLY_INFER_BACKEND=llama) and leaving it unset uses the
// GoInfer CPU backend.
func TestLocalInferenceLive(t *testing.T) {
	modelPath := os.Getenv("TINGLY_INFER_MODEL")
	if modelPath == "" {
		t.Skip("set TINGLY_INFER_MODEL to a local GGUF to run the local inference gateway test")
	}
	modelID := os.Getenv("TINGLY_INFER_MODEL_ID")
	if modelID == "" {
		modelID = "qwen2.5-0.5b"
	}
	const alias = "local-chat"

	appConfig, err := appconfig.NewAppConfig(appconfig.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	cfg := appConfig.GetGlobalConfig()
	cfg.LocalInference = localinfer.Config{Models: []localinfer.ModelConfig{{
		ID:      modelID,
		Path:    modelPath,
		Backend: os.Getenv("TINGLY_INFER_BACKEND"),
		Library: os.Getenv("TINGLY_INFER_LIB"),
		Context: 2048,
		Queue:   4,
		Preload: true,
	}}}
	ts := NewTestServerFromConfig(appConfig)
	defer ts.server.Cancel()()

	require.NoError(t, appConfig.AddProvider(&typ.Provider{
		UUID:     "local-infer",
		Name:     "Local",
		APIBase:  typ.NativeInferBase,
		APIStyle: protocol.APIStyleAnthropic,
		AuthType: typ.AuthTypeAPIKey,
		Token:    "local",
		Enabled:  true,
		Timeout:  180,
	}))
	ruleUC := usecase.NewRuleUseCase(cfg)
	for _, scn := range []typ.RuleScenario{typ.ScenarioOpenAI, typ.ScenarioAnthropic} {
		_, err := ruleUC.Create(usecase.CreateRuleRequest{
			Scenario:     scn,
			RequestModel: alias,
			Services: []*loadbalance.Service{{
				Provider: "local-infer",
				Model:    modelID,
				Weight:   1,
				Active:   true,
			}},
		})
		require.NoError(t, err)
	}

	gateway := httptest.NewServer(ts.ginEngine)
	defer gateway.Close()
	client := gateway.Client()
	client.Timeout = 180 * time.Second
	token := cfg.GetModelToken()

	post := func(path string, headers map[string]string, body any) (*http.Response, string) {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, gateway.URL+path, bytes.NewReader(raw))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		require.NoError(t, err)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp, string(data)
	}
	anthropicHeaders := map[string]string{"x-api-key": token, "anthropic-version": "2023-06-01"}
	openaiHeaders := map[string]string{"Authorization": "Bearer " + token}

	// Unauthenticated requests are still rejected by the model-token middleware.
	unauth, _ := post("/tingly/anthropic/v1/messages", map[string]string{"anthropic-version": "2023-06-01"},
		map[string]any{"model": alias, "max_tokens": 8, "messages": []map[string]string{{"role": "user", "content": "hi"}}})
	require.Equal(t, http.StatusUnauthorized, unauth.StatusCode)

	const prompt = "Count from one to three, comma separated."

	// --- Anthropic Messages, non-stream ---
	resp, body := post("/tingly/anthropic/v1/messages", anthropicHeaders, map[string]any{
		"model": alias, "max_tokens": 32,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var anth struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &anth))
	require.Len(t, anth.Content, 1)
	require.NotEmpty(t, anth.Content[0].Text)
	require.Equal(t, "end_turn", anth.StopReason)
	require.Positive(t, anth.Usage.InputTokens)
	require.Positive(t, anth.Usage.OutputTokens)
	anthText := anth.Content[0].Text
	t.Logf("anthropic non-stream: %q usage=%d/%d", anthText, anth.Usage.InputTokens, anth.Usage.OutputTokens)

	// --- Anthropic Messages, stream ---
	resp, body = post("/tingly/anthropic/v1/messages", anthropicHeaders, map[string]any{
		"model": alias, "max_tokens": 32, "stream": true,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	require.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
	anthStream := parseAnthropicSSE(t, body)
	require.NotEmpty(t, anthStream.text)
	require.Equal(t, anthText, anthStream.text)
	require.Positive(t, anthStream.inputTokens)
	require.Positive(t, anthStream.outputTokens)
	t.Logf("anthropic stream: %q usage=%d/%d events=%d", anthStream.text, anthStream.inputTokens, anthStream.outputTokens, anthStream.events)

	// --- OpenAI Chat Completions, non-stream ---
	resp, body = post("/tingly/openai/v1/chat/completions", openaiHeaders, map[string]any{
		"model": alias, "max_tokens": 32,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var oai struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &oai))
	require.Len(t, oai.Choices, 1)
	require.NotEmpty(t, oai.Choices[0].Message.Content)
	require.Equal(t, "stop", oai.Choices[0].FinishReason)
	require.Positive(t, oai.Usage.TotalTokens)
	oaiText := oai.Choices[0].Message.Content
	t.Logf("openai non-stream: %q usage=%d/%d", oaiText, oai.Usage.PromptTokens, oai.Usage.CompletionTokens)

	// --- OpenAI Chat Completions, stream ---
	resp, body = post("/tingly/openai/v1/chat/completions", openaiHeaders, map[string]any{
		"model": alias, "max_tokens": 32, "stream": true,
		"stream_options": map[string]bool{"include_usage": true},
		"messages":       []map[string]string{{"role": "user", "content": prompt}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	require.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
	oaiStream := parseOpenAISSE(t, body)
	require.NotEmpty(t, oaiStream.text)
	require.Equal(t, oaiText, oaiStream.text)
	require.Equal(t, oai.Usage.TotalTokens, oaiStream.totalTokens)
	t.Logf("openai stream: %q totals=%v", oaiStream.text, oaiStream.totals)

	// --- Tool call, Anthropic non-stream (forced) ---
	tools := []map[string]any{{
		"name":        "get_weather",
		"description": "Get the weather for a city",
		"input_schema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"city": map[string]any{"type": "string"}},
			"required":   []string{"city"},
		},
	}}
	resp, body = post("/tingly/anthropic/v1/messages", anthropicHeaders, map[string]any{
		"model": alias, "max_tokens": 96, "tools": tools,
		"tool_choice": map[string]any{"type": "tool", "name": "get_weather"},
		"messages":    []map[string]string{{"role": "user", "content": "What is the weather in Paris?"}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var toolResp struct {
		Content []struct {
			Type  string         `json:"type"`
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &toolResp))
	require.Equal(t, "tool_use", toolResp.StopReason)
	require.Len(t, toolResp.Content, 1)
	require.Equal(t, "tool_use", toolResp.Content[0].Type)
	require.Equal(t, "get_weather", toolResp.Content[0].Name)
	require.NotEmpty(t, toolResp.Content[0].ID)
	require.Equal(t, "Paris", toolResp.Content[0].Input["city"])
	t.Logf("anthropic tool: %s(%v) stop=%s", toolResp.Content[0].Name, toolResp.Content[0].Input, toolResp.StopReason)

	// --- Tool call, OpenAI non-stream (required) ---
	oaiTools := []map[string]any{{
		"type": "function",
		"function": map[string]any{
			"name":        "get_weather",
			"description": "Get the weather for a city",
			"parameters": map[string]any{
				"type":       "object",
				"properties": map[string]any{"city": map[string]any{"type": "string"}},
				"required":   []string{"city"},
			},
		},
	}}
	resp, body = post("/tingly/openai/v1/chat/completions", openaiHeaders, map[string]any{
		"model": alias, "max_tokens": 96, "tools": oaiTools, "tool_choice": "required",
		"messages": []map[string]string{{"role": "user", "content": "What is the weather in Paris? Use the tool."}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var oaiTool struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &oaiTool))
	require.Len(t, oaiTool.Choices, 1)
	require.Equal(t, "tool_calls", oaiTool.Choices[0].FinishReason)
	require.Len(t, oaiTool.Choices[0].Message.ToolCalls, 1)
	require.Equal(t, "get_weather", oaiTool.Choices[0].Message.ToolCalls[0].Function.Name)
	require.Contains(t, oaiTool.Choices[0].Message.ToolCalls[0].Function.Arguments, "Paris")
	t.Logf("openai tool: %s(%s)", oaiTool.Choices[0].Message.ToolCalls[0].Function.Name, oaiTool.Choices[0].Message.ToolCalls[0].Function.Arguments)
}

type anthropicStreamResult struct {
	text                      string
	inputTokens, outputTokens int
	events                    int
}

func parseAnthropicSSE(t *testing.T, body string) anthropicStreamResult {
	t.Helper()
	var out anthropicStreamResult
	var text strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		out.events++
		var ev struct {
			Type  string `json:"type"`
			Delta struct {
				Text string `json:"text"`
			} `json:"delta"`
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		require.NoError(t, json.Unmarshal([]byte(data), &ev), data)
		switch ev.Type {
		case "content_block_delta":
			text.WriteString(ev.Delta.Text)
		case "message_delta":
			out.inputTokens = ev.Usage.InputTokens
			out.outputTokens = ev.Usage.OutputTokens
		case "error":
			t.Fatalf("stream error event: %s", data)
		}
	}
	require.NoError(t, scanner.Err())
	out.text = text.String()
	return out
}

type openAIStreamResult struct {
	text        string
	totals      []int
	totalTokens int
}

func parseOpenAISSE(t *testing.T, body string) openAIStreamResult {
	t.Helper()
	var out openAIStreamResult
	var text strings.Builder
	var done bool
	for line := range strings.SplitSeq(body, "\n") {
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
				TotalTokens int `json:"total_tokens"`
			} `json:"usage"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		require.NoError(t, json.Unmarshal([]byte(data), &chunk), data)
		if chunk.Usage != nil {
			out.totals = append(out.totals, chunk.Usage.TotalTokens)
			out.totalTokens = chunk.Usage.TotalTokens
		}
		for _, choice := range chunk.Choices {
			text.WriteString(choice.Delta.Content)
		}
	}
	require.True(t, done, "stream ended without [DONE]")
	out.text = text.String()
	return out
}
