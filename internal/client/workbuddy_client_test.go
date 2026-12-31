package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/oauth"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// A WorkBuddy provider sends chat completions to {origin}/v2/chat/completions
// with the bearer plus the client identification the login used, and reads its
// models from {origin}/v3/config.
func TestWorkBuddyClientWire(t *testing.T) {
	var chatHeaders http.Header
	mux := http.NewServeMux()
	var chatBody map[string]any
	mux.HandleFunc("/v2/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		chatHeaders = r.Header.Clone()
		_ = json.NewDecoder(r.Body).Decode(&chatBody)
		// WorkBuddy refuses a chat that is not streamed.
		if chatBody["stream"] != true {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":11100,"msg":"stream required"}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range []string{
			`{"id":"c1","object":"chat.completion.chunk","model":"deepseek-v3","choices":[{"index":0,"delta":{"role":"assistant","content":"h"}}]}`,
			`{"id":"c1","object":"chat.completion.chunk","model":"deepseek-v3","choices":[{"index":0,"delta":{"content":"i"},"finish_reason":"stop"}]}`,
			`{"id":"c1","object":"chat.completion.chunk","model":"deepseek-v3","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`,
		} {
			_, _ = w.Write([]byte("data: " + line + "\n\n"))
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	})
	mux.HandleFunc("/v3/config", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer at-1", r.Header.Get("Authorization"))
		assert.Equal(t, ai.WorkBuddyConfigUserAgent, r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"models":[{"id":"deepseek-v3"},{"name":"glm-4.6"},{"id":"deepseek-v3"},{}]}}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	provider := &typ.Provider{
		UUID:     "wb-1",
		Name:     "WorkBuddy",
		APIBase:  server.URL + "/v2",
		APIStyle: protocol.APIStyleOpenAI,
		AuthType: typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{
			Issuer:      ai.IssuerWorkBuddyCN,
			AccessToken: "at-1",
			ExtraFields: map[string]interface{}{oauth.WorkBuddyMetaUserID: "u-42"},
		},
	}

	c, err := NewWorkBuddyClient(provider, "deepseek-v3", typ.SessionID{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	resp, err := c.ChatCompletionsNew(context.Background(), openai.ChatCompletionNewParams{
		Model:    "deepseek-v3",
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hello")},
	})
	require.NoError(t, err)
	assert.Equal(t, "hi", resp.Choices[0].Message.Content)
	assert.Equal(t, int64(5), resp.Usage.TotalTokens)
	assert.Equal(t, true, chatBody["stream"], "a complete call is sent as a stream")
	assert.Equal(t, "Bearer at-1", chatHeaders.Get("Authorization"))
	assert.Equal(t, "copilot.tencent.com", chatHeaders.Get("X-Domain"))
	assert.Equal(t, ai.WorkBuddyProduct, chatHeaders.Get("X-Product"))
	assert.Equal(t, "WorkBuddy", chatHeaders.Get("X-IDE-Type"))
	assert.Equal(t, "conversation", chatHeaders.Get("X-Agent-Purpose"))
	assert.Empty(t, chatHeaders.Get("X-Agent-Type"), "only the international build sends X-Agent-Type")
	assert.Equal(t, "u-42", chatHeaders.Get("X-User-Id"))
	assert.Equal(t, ai.WorkBuddyUserAgent, chatHeaders.Get("User-Agent"))

	models, err := c.ListModels(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"deepseek-v3", "glm-4.6"}, models.Models)
}

func TestParseWorkBuddyModelsPrefersCLIAgent(t *testing.T) {
	got, err := parseWorkBuddyModels([]byte(`{"code":0,"data":{"models":[{"id":"a"},{"id":"b"},{"id":"c"}],"agents":[{"name":"craft","models":["a"]},{"name":"cli","models":["b","c","b",""]}]}}`))
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "c"}, got)
}

func TestParseWorkBuddyModelsError(t *testing.T) {
	_, err := parseWorkBuddyModels([]byte(`{"code":401,"msg":"token expired"}`))
	assert.ErrorContains(t, err, "token expired")
}

func TestPoolRoutesWorkBuddy(t *testing.T) {
	provider := &typ.Provider{
		UUID: "wb-2", Name: "WorkBuddy", APIBase: "https://www.workbuddy.ai/v2", APIStyle: protocol.APIStyleOpenAI,
		AuthType:    typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at"},
	}
	c := NewClientPool().GetOpenAIClient(context.Background(), provider, "m")
	require.NotNil(t, c)
	_, ok := c.(*WorkBuddyClient)
	assert.True(t, ok, "pool returns %T, want *WorkBuddyClient", c)
}

// A tool whose name WorkBuddy refuses goes out renamed and comes back under
// the name the client declared, through the real client and round tripper.
func TestWorkBuddyClientToolNameRoundTrip(t *testing.T) {
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"fs_read","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(server.Close)

	provider := &typ.Provider{
		UUID: "wb-2", Name: "WorkBuddy", APIBase: server.URL + "/v2", APIStyle: protocol.APIStyleOpenAI,
		AuthType:    typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at-1"},
	}
	c, err := NewWorkBuddyClient(provider, "m", typ.SessionID{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	resp, err := c.ChatCompletionsNew(context.Background(), openai.ChatCompletionNewParams{
		Model:    "m",
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("read it")},
		Tools: []openai.ChatCompletionToolUnionParam{openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name: "fs.read", Parameters: openai.FunctionParameters{"type": "object"},
		})},
	})
	require.NoError(t, err)
	assert.Equal(t, "fs_read", sent["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)["name"])
	require.Len(t, resp.Choices[0].Message.ToolCalls, 1)
	assert.Equal(t, "fs.read", resp.Choices[0].Message.ToolCalls[0].Function.Name)
}

// An upstream refusal keeps its HTTP status through the stream fallback.
func TestWorkBuddyClientChatErrorKeepsStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"msg":"token expired"}`))
	}))
	t.Cleanup(server.Close)
	provider := &typ.Provider{
		UUID: "wb-3", Name: "WorkBuddy", APIBase: server.URL + "/v2", APIStyle: protocol.APIStyleOpenAI,
		AuthType:    typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at-1"},
	}
	c, err := NewWorkBuddyClient(provider, "m", typ.SessionID{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	_, err = c.ChatCompletionsNew(context.Background(), openai.ChatCompletionNewParams{
		Model: "m", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
	})
	var apiErr *openai.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusUnauthorized, apiErr.StatusCode)
}

// Chat SSE stream answering "hi" with usage, as WorkBuddy sends it.
const workbuddyChatResponsesSSE = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n" +
	"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
	"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n" +
	"data: [DONE]\n\n"

func newWorkBuddyResponsesClient(t *testing.T, serverURL string) *WorkBuddyClient {
	t.Helper()
	provider := &typ.Provider{
		UUID: "wb-responses", Name: "WorkBuddy", APIBase: serverURL + "/v2", APIStyle: protocol.APIStyleOpenAI,
		AuthType:    typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at-1"},
	}
	c, err := NewWorkBuddyClient(provider, "m", typ.SessionID{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func workbuddyResponsesReq() responses.ResponseNewParams {
	return responses.ResponseNewParams{
		Model: "m",
		Input: responses.ResponseNewParamsInputUnion{OfString: param.NewOpt("hello")},
	}
}

// A model without a /responses upstream still answers a Responses request (the
// rule Endpoint probe, a direct call) over chat completions.
func TestWorkBuddyClientResponsesNewFallsBackToChat(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var responsesPath, chatPath bool
			var chatBody map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/responses":
					responsesPath = true
					http.Error(w, `{"code":404,"msg":"not found"}`, status)
				case "/v2/chat/completions":
					chatPath = true
					_ = json.NewDecoder(r.Body).Decode(&chatBody)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte(workbuddyChatResponsesSSE))
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)

			c := newWorkBuddyResponsesClient(t, server.URL)
			resp, err := c.ResponsesNew(context.Background(), workbuddyResponsesReq())
			require.NoError(t, err)
			assert.True(t, responsesPath, "the request tries /responses first")
			assert.True(t, chatPath, "the fallback serves the request over chat")
			assert.Equal(t, "hi", resp.OutputText())
			assert.EqualValues(t, 4, resp.Usage.TotalTokens)
			assert.Equal(t, true, chatBody["stream"])
		})
	}
}

// A model WorkBuddy serves on /responses is called there, not over chat.
func TestWorkBuddyClientResponsesNewUsesUpstream(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_1","object":"response","status":"completed","model":"m","output":[{"type":"message","id":"msg_1","status":"completed","role":"assistant","content":[{"type":"output_text","text":"native","annotations":[]}]}]}`))
	}))
	t.Cleanup(server.Close)

	c := newWorkBuddyResponsesClient(t, server.URL)
	resp, err := c.ResponsesNew(context.Background(), workbuddyResponsesReq())
	require.NoError(t, err)
	assert.Equal(t, "/v2/responses", path)
	assert.Equal(t, "native", resp.OutputText())
}

// A failure other than "endpoint missing" is returned as is; chat is not
// attempted.
func TestWorkBuddyClientResponsesNewDoesNotFallBackOnOtherErrors(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v2/responses" {
			http.Error(w, `{"code":500,"msg":"upstream failed"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(workbuddyChatResponsesSSE))
	}))
	t.Cleanup(server.Close)

	c := newWorkBuddyResponsesClient(t, server.URL)
	_, err := c.ResponsesNew(context.Background(), workbuddyResponsesReq())
	var apiErr *openai.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.StatusCode)
	assert.Equal(t, []string{"/v2/responses"}, paths)
}

func collectWorkBuddyResponsesStream(t *testing.T, stream *openaistream.Stream[responses.ResponseStreamEventUnion]) (*responses.ResponseStreamEventUnion, []string) {
	t.Helper()
	defer stream.Close()
	var types []string
	var completed *responses.ResponseStreamEventUnion
	for stream.Next() {
		ev := stream.Current()
		types = append(types, ev.Type)
		if ev.Type == "response.completed" {
			e := ev
			completed = &e
		}
	}
	require.NoError(t, stream.Err())
	return completed, types
}

func TestWorkBuddyClientResponsesNewStreamingFallsBackToChat(t *testing.T) {
	var chatBody map[string]any
	var chatPath bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/responses":
			http.Error(w, `{"code":404,"msg":"not found"}`, http.StatusNotFound)
		case "/v2/chat/completions":
			chatPath = true
			_ = json.NewDecoder(r.Body).Decode(&chatBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(workbuddyChatResponsesSSE))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	c := newWorkBuddyResponsesClient(t, server.URL)
	stream := c.ResponsesNewStreaming(context.Background(), workbuddyResponsesReq())
	require.NotNil(t, stream)

	completed, types := collectWorkBuddyResponsesStream(t, stream)
	assert.True(t, chatPath, "the stream falls back to chat")
	assert.Equal(t, true, chatBody["stream"])
	require.NotNil(t, completed, "stream events: %v", types)
	assert.Equal(t, "hi", completed.Response.OutputText())
	assert.EqualValues(t, 4, completed.Response.Usage.TotalTokens)
}

func TestWorkBuddyClientResponsesNewStreamingUsesUpstream(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":1,\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"m\",\"output\":[{\"type\":\"message\",\"id\":\"msg_1\",\"status\":\"completed\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"native\",\"annotations\":[]}]}]}}\n\n"))
	}))
	t.Cleanup(server.Close)

	c := newWorkBuddyResponsesClient(t, server.URL)
	stream := c.ResponsesNewStreaming(context.Background(), workbuddyResponsesReq())
	require.NotNil(t, stream)

	completed, types := collectWorkBuddyResponsesStream(t, stream)
	assert.Equal(t, "/v2/responses", path)
	require.NotNil(t, completed, "stream events: %v", types)
	assert.Equal(t, "native", completed.Response.OutputText())
}

// Tool calls from the chat fallback come back as Responses function_call
// items, in both the complete and the streamed response.
func TestWorkBuddyClientResponsesFallbackToolCalls(t *testing.T) {
	const toolSSE = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"fs_read\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"a\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n" +
		"data: [DONE]\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/responses" {
			http.Error(w, `{"code":404,"msg":"not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(toolSSE))
	}))
	t.Cleanup(server.Close)

	c := newWorkBuddyResponsesClient(t, server.URL)
	req := workbuddyResponsesReq()
	req.Tools = []responses.ToolUnionParam{{
		OfFunction: &responses.FunctionToolParam{
			Name:       "fs.read",
			Parameters: map[string]any{"type": "object"},
		},
	}}

	resp, err := c.ResponsesNew(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, resp.Output, 1)
	// WorkBuddy's transport renames the tool out and back, so the client sees
	// the name it declared.
	fc := resp.Output[0].AsFunctionCall()
	assert.Equal(t, "fs.read", fc.Name)
	assert.Equal(t, "call_1", fc.CallID)
	assert.Equal(t, `{"path":"a"}`, fc.Arguments)

	stream := c.ResponsesNewStreaming(context.Background(), req)
	require.NotNil(t, stream)
	defer stream.Close()
	var done *responses.ResponseFunctionToolCall
	for stream.Next() {
		ev := stream.Current()
		if ev.Type == "response.output_item.done" && ev.Item.Type == "function_call" {
			item := ev.Item.AsFunctionCall()
			done = &item
		}
	}
	require.NoError(t, stream.Err())
	require.NotNil(t, done)
	assert.Equal(t, "fs.read", done.Name)
	assert.Equal(t, "call_1", done.CallID)
	assert.Equal(t, `{"path":"a"}`, done.Arguments)
}
