package probe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Chat SSE stream answering "hi" with usage, as WorkBuddy sends it.
const workbuddyProbeChatSSE = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n" +
	"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
	"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n" +
	"data: [DONE]\n\n"

// A WorkBuddy provider whose upstream has no /responses endpoint: the
// Responses probe falls back to chat completions, for both the complete and
// the streaming probe.
func TestProbeOpenAIResponsesWorkBuddyChatFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/chat/completions" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, workbuddyProbeChatSSE)
			return
		}
		http.Error(w, `{"code":404,"msg":"not found"}`, http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	provider := &typ.Provider{
		UUID: "wb-probe", Name: "WorkBuddy", APIBase: server.URL + "/v2", APIStyle: protocol.APIStyleOpenAI,
		AuthType:    typ.AuthTypeOAuth,
		OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at-1"},
	}
	c, err := client.NewWorkBuddyClient(provider, "m", typ.SessionID{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	for _, stream := range []bool{false, true} {
		name := "complete"
		if stream {
			name = "stream"
		}
		t.Run(name, func(t *testing.T) {
			res, err := probeOpenAIResponses(context.Background(), c, probeParams{
				Model: "m", Message: "hello", Stream: stream,
			})
			require.NoError(t, err)
			require.NotNil(t, res)
			assert.True(t, res.Success)
			assert.Equal(t, stream, res.Stream)
			assert.Contains(t, res.Content, `"text":"hi"`)
			require.NotNil(t, res.Usage)
			assert.Equal(t, 3, res.Usage.InputTokens)
			assert.Equal(t, 1, res.Usage.OutputTokens)
		})
	}
}
