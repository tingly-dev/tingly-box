package protocolserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Providers stored without a timeout (e.g. added through the CLI) have
// Timeout == 0. count_tokens must fall back to the default instead of
// building an already-expired context; the earlier code failed every call
// with "context deadline exceeded".
func TestAnthropicCountTokens_ZeroProviderTimeout(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"input_tokens":7}`)
	}))
	defer upstream.Close()

	ph := NewHandler(ProtocolHandlerDeps{ClientPool: client.NewClientPool()})
	provider := &typ.Provider{
		UUID:     "p-timeout-zero",
		Name:     "vmodel",
		APIBase:  upstream.URL,
		APIStyle: protocol.APIStyleAnthropic,
		Token:    "sk-test",
		AuthType: typ.AuthTypeAPIKey,
		Enabled:  true,
		Timeout:  0,
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens", nil)

	ph.anthropicCountTokens(c, provider, "amp-test", anthropic.BetaMessageCountTokensParams{Model: "amp-test"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"input_tokens":7`)
	assert.Equal(t, "/v1/messages/count_tokens", gotPath)
}
