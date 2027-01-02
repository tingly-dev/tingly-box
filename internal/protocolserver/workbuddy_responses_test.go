package protocolserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Responses passthrough to a WorkBuddy model without a /responses upstream
// falls back to chat completions, complete and streamed (the gateway path a
// rule forced to Responses takes).
func TestWorkBuddyResponsesPassthroughFallsBackToChat(t *testing.T) {
	const chatSSE = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n" +
		"data: [DONE]\n\n"
	for _, streaming := range []bool{false, true} {
		name := "complete"
		if streaming {
			name = "stream"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/responses" {
					http.Error(w, `{"code":404,"msg":"not found"}`, http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(chatSSE))
			}))
			t.Cleanup(server.Close)

			cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
			require.NoError(t, err)
			wb := &typ.Provider{
				UUID: "wb-responses", Name: "WorkBuddy", Enabled: true, APIStyle: "openai", APIBase: server.URL + "/v2",
				AuthType: typ.AuthTypeOAuth, OAuthDetail: &typ.OAuthDetail{Issuer: ai.IssuerWorkBuddy, AccessToken: "at-1"},
			}
			require.NoError(t, cfg.AddProvider(wb))
			ph := NewHandler(ProtocolHandlerDeps{Config: cfg, ClientPool: client.NewClientPool()})

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			reqCtx := &transform.TransformContext{
				Context:       c.Request.Context(),
				RequestModel:  "m",
				ResponseModel: "m",
				IsStreaming:   streaming,
				Request: &responses.ResponseNewParams{
					Model: "m",
					Input: responses.ResponseNewParamsInputUnion{OfString: param.NewOpt("hello")},
				},
			}
			if streaming {
				ph.streamOpenAIResponses(c, reqCtx, wb)
			} else {
				ph.nonstreamOpenAIResponses(c, reqCtx, wb)
			}
			require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
			assert.Contains(t, rec.Body.String(), "hi")
		})
	}
}
