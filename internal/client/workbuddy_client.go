package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	protocolstream "github.com/tingly-dev/tingly-box/internal/protocol/stream"
	"github.com/tingly-dev/tingly-box/internal/protocol/toolnamespace"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// guard
var _ OpenAIClientInterface = (*WorkBuddyClient)(nil)

// WorkBuddyClient wraps OpenAIClient for WorkBuddy OAuth providers. The
// upstream is OpenAI chat completions at {origin}/v2/chat/completions, so the
// wrapper adds only the client identification headers (workbuddyRoundTripper)
// and the model list, which WorkBuddy serves from /v3/config rather than
// /models. See .design/workbuddy-oauth.md.
type WorkBuddyClient struct {
	*OpenAIClient
	httpClient *http.Client
	origin     string
}

// NewWorkBuddyClient creates a WorkBuddy client wrapper.
func NewWorkBuddyClient(provider *typ.Provider, model string, sessionID typ.SessionID) (*WorkBuddyClient, error) {
	if provider.OAuthDetail == nil {
		return nil, fmt.Errorf("workbuddy client requires OAuth configuration")
	}
	if !ai.IsWorkBuddyIssuer(provider.OAuthDetail.GetIssuer()) {
		return nil, fmt.Errorf("workbuddy client can only work for WorkBuddy providers")
	}

	transport := newWorkBuddyRoundTripper(createSessionBoundTransport(provider, sessionID), provider, sessionID)
	httpClient := &http.Client{
		Transport: wrapWithLogging(transport, provider),
	}

	base, err := NewOpenAIClient(provider, model, sessionID, option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, fmt.Errorf("failed to create base OpenAI client: %w", err)
	}

	return &WorkBuddyClient{
		OpenAIClient: base,
		httpClient:   httpClient,
		origin:       strings.TrimSuffix(strings.TrimSuffix(provider.APIBase, "/"), "/v2"),
	}, nil
}

// ChatCompletionsNew answers a complete call from a stream: WorkBuddy refuses
// a chat that is not streamed, so the request is sent with stream: true and
// the chunks are assembled into the one ChatCompletion the caller expects.
// This is the same fallback CodexClient.ResponsesNew makes for the ChatGPT
// backend, kept at the client so every complete-call path (passthrough,
// cross-protocol, stage, tool engine) gets it. A stream that yields no answer
// is an EmptyResponseError, so failover can retry it.
func (c *WorkBuddyClient) ChatCompletionsNew(ctx context.Context, req openai.ChatCompletionNewParams) (*openai.ChatCompletion, error) {
	// Ask for the closing usage chunk, so the assembled answer carries usage.
	req.StreamOptions.IncludeUsage = openai.Bool(true)
	stream := c.OpenAIClient.ChatCompletionsNewStreaming(ctx, req)
	if stream == nil {
		return nil, fmt.Errorf("workbuddy: chat stream not started")
	}
	defer stream.Close()

	acc := openai.ChatCompletionAccumulator{}
	for stream.Next() {
		if !acc.AddChunk(stream.Current()) {
			return nil, fmt.Errorf("workbuddy: malformed chat stream chunk")
		}
	}
	if err := stream.Err(); err != nil {
		// An upstream refusal keeps its status; only a stream that broke
		// before any answer is an empty response.
		var apiErr *openai.Error
		if !errors.As(err, &apiErr) && acc.ID == "" && len(acc.Choices) == 0 {
			return nil, &protocol.EmptyResponseError{Err: err}
		}
		return nil, err
	}
	if len(acc.Choices) == 0 {
		return nil, &protocol.EmptyResponseError{Err: fmt.Errorf("workbuddy: chat stream ended without an answer")}
	}
	completion := acc.ChatCompletion
	completion.Object = "chat.completion"
	return &completion, nil
}

// ResponsesNew sends a Responses request upstream. WorkBuddy is a mixed
// gateway: some models are served on /responses, the rest only on chat
// completions, and the model list does not say which. So the request goes to
// /responses first, and a refusal that means "no such endpoint" (404/405/501)
// is answered over chat completions instead: the request is converted to chat,
// served through ChatCompletionsNew and mapped back to a Response.
func (c *WorkBuddyClient) ResponsesNew(ctx context.Context, req responses.ResponseNewParams) (*responses.Response, error) {
	resp, err := c.OpenAIClient.ResponsesNew(ctx, req)
	if err == nil || !workbuddyNoResponsesEndpoint(err) {
		return resp, err
	}
	chatReq := request.ConvertOpenAIResponsesToChat(&req, 0)
	completion, err := c.ChatCompletionsNew(ctx, *chatReq)
	if err != nil {
		return nil, err
	}
	return workbuddyChatToResponse(&req, completion)
}

// ResponsesNewStreaming streams from the upstream /responses endpoint, with
// the same chat fallback as ResponsesNew for a model whose upstream has no
// /responses endpoint: the chat stream is converted to Responses events.
func (c *WorkBuddyClient) ResponsesNewStreaming(ctx context.Context, req responses.ResponseNewParams) *ssestream.Stream[responses.ResponseStreamEventUnion] {
	stream := c.OpenAIClient.ResponsesNewStreaming(ctx, req)
	if stream != nil && !workbuddyNoResponsesEndpoint(stream.Err()) {
		return stream
	}
	if stream != nil {
		_ = stream.Close()
	}
	chatReq := request.ConvertOpenAIResponsesToChat(&req, 0)
	chatReq.StreamOptions.IncludeUsage = openai.Bool(true)
	chatStream := c.OpenAIClient.ChatCompletionsNewStreaming(ctx, *chatReq)
	if chatStream == nil {
		return nil
	}
	return ssestream.NewStreamWithBetaIterator[responses.ResponseStreamEventUnion](
		newWorkBuddyChatResponsesIterator(chatStream, req.Model, toolnamespace.IndexOf(req.Tools)), nil)
}

// workbuddyNoResponsesEndpoint reports whether err says the upstream does not
// serve /responses for the model, as opposed to a real failure of the call.
func workbuddyNoResponsesEndpoint(err error) bool {
	var apiErr *openai.Error
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	return false
}

// workbuddyChatToResponse maps a chat completion to a Responses object with
// the canonical chat-to-Responses conversion.
func workbuddyChatToResponse(req *responses.ResponseNewParams, completion *openai.ChatCompletion) (*responses.Response, error) {
	converted := nonstream.ConvertChatToResponsesWire(completion, req.Model, string(completion.Model), toolnamespace.IndexOf(req.Tools))
	raw, err := json.Marshal(converted)
	if err != nil {
		return nil, fmt.Errorf("workbuddy: build responses object: %w", err)
	}
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("workbuddy: build responses object: %w", err)
	}
	return &resp, nil
}

// workbuddyChatResponsesIterator adapts a chat completion stream to the
// Responses stream event type through the protocol stream converter.
type workbuddyChatResponsesIterator struct {
	chat    *ssestream.Stream[openai.ChatCompletionChunk]
	conv    protocolstream.StreamConverter
	current responses.ResponseStreamEventUnion
	err     error
}

func newWorkBuddyChatResponsesIterator(chat *ssestream.Stream[openai.ChatCompletionChunk], model string, namespaces toolnamespace.Index) *workbuddyChatResponsesIterator {
	return &workbuddyChatResponsesIterator{
		chat: chat,
		conv: protocolstream.NewChatToResponsesConverter(chat, model, namespaces),
	}
}

func (it *workbuddyChatResponsesIterator) Next() bool {
	if it.err != nil {
		return false
	}
	event, done, err := it.conv.Next()
	if err != nil {
		it.err = err
		return false
	}
	if done {
		return false
	}
	raw, err := json.Marshal(event)
	if err != nil {
		it.err = err
		return false
	}
	var out responses.ResponseStreamEventUnion
	if err := json.Unmarshal(raw, &out); err != nil {
		it.err = err
		return false
	}
	it.current = out
	return true
}

func (it *workbuddyChatResponsesIterator) Current() responses.ResponseStreamEventUnion {
	return it.current
}

func (it *workbuddyChatResponsesIterator) Err() error { return it.err }

func (it *workbuddyChatResponsesIterator) Close() error { return it.chat.Close() }

// ListModels reads the account's model list from GET {origin}/v3/config.
func (c *WorkBuddyClient) ListModels(ctx context.Context) (*ModelListResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+"/v3/config", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.GetProvider().GetAccessToken())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("workbuddy models: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("workbuddy models: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return &ModelListResult{Raw: json.RawMessage(raw)}, fmt.Errorf("workbuddy models: status %d", resp.StatusCode)
	}
	models, err := parseWorkBuddyModels(raw)
	if err != nil {
		return &ModelListResult{Raw: json.RawMessage(raw)}, err
	}
	return &ModelListResult{Models: models, Raw: json.RawMessage(raw)}, nil
}

// parseWorkBuddyModels extracts model ids from a /v3/config body:
// {code, data: {models: [{id|name|model, ...}]}}. A non-zero code is an error
// carrying the server's message.
func parseWorkBuddyModels(raw []byte) ([]string, error) {
	var env struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Models []struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Model string `json:"model"`
			} `json:"models"`
			// Agents name the models each client agent may use; the CLI
			// agent's are the ones chats are served for.
			Agents []struct {
				Name   string   `json:"name"`
				Models []string `json:"models"`
			} `json:"agents"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("workbuddy models: decode: %w", err)
	}
	if env.Code != nil && *env.Code != 0 {
		return nil, fmt.Errorf("workbuddy models: code=%d msg=%s", *env.Code, env.Msg)
	}
	for _, agent := range env.Data.Agents {
		if agent.Name == "cli" && len(agent.Models) > 0 {
			return dedupeNonEmpty(agent.Models), nil
		}
	}
	seen := make(map[string]bool, len(env.Data.Models))
	models := make([]string, 0, len(env.Data.Models))
	for _, m := range env.Data.Models {
		id := m.ID
		if id == "" {
			id = m.Model
		}
		if id == "" {
			id = m.Name
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
	}
	return models, nil
}

func dedupeNonEmpty(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
