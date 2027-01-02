package virtualserver

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	anthropicvm "github.com/tingly-dev/tingly-box/vmodel/anthropic"
)

func autoModeEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	svc := NewService()
	anthropicvm.RegisterAutoModeMocks(svc.GetAnthropicRegistry())
	svc.SetupAnthropicRoutes(engine.Group(""))
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return srv
}

const reviewBody = `"max_tokens":64,"messages":[{"role":"user","content":"hi"}]`
const safeguardsField = `,"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"v":1}}]`

func sseDelta(t *testing.T, body string) string {
	for _, f := range strings.Split(body, "\n\n") {
		if strings.Contains(f, "event: message_delta") {
			return strings.SplitN(f, "data: ", 2)[1]
		}
	}
	t.Fatalf("no message_delta in %s", body)
	return ""
}

func TestVModelSafeguardResults(t *testing.T) {
	srv := autoModeEndpoint(t)
	const id = "toolu_virtual_review"
	cases := []struct{ model, key, want string }{
		{"virtual-auto-review-allow", "0.status.tool_uses." + id + ".outcome", "not_flagged"},
		{"virtual-auto-review-flag", "0.status.tool_uses." + id + ".outcome", "flagged"},
		{"virtual-auto-review-flag", "0.status.tool_uses." + id + ".explanation", "flagged by the virtual reviewer"},
		{"virtual-auto-review-unavailable", "0.status.tool_uses." + id + ".reason", "error"},
		{"virtual-auto-review-unsupported", "0.status.type", "unsupported"},
	}
	for _, c := range cases {
		// non-streaming: top level
		b := postMessages(t, srv, `{"model":"`+c.model+`",`+reviewBody+safeguardsField+`}`)
		require.Equal(t, c.want, gjson.Get(b, "safeguard_results."+c.key).String(), c.model+" "+b)
		// streaming: inside delta of the final message_delta
		sb := postMessages(t, srv, `{"model":"`+c.model+`","stream":true,`+reviewBody+safeguardsField+`}`)
		d := sseDelta(t, sb)
		require.Equal(t, c.want, gjson.Get(d, "delta.safeguard_results."+c.key).String(), c.model+" "+sb)
		require.False(t, gjson.Get(d, "safeguard_results").Exists(), "must not sit beside delta")
	}

	// no safeguards in the request => no results, even from a reviewing model
	b := postMessages(t, srv, `{"model":"virtual-auto-review-allow",`+reviewBody+`}`)
	require.False(t, gjson.Get(b, "safeguard_results").Exists(), b)
	// a model that does not review adds none
	b = postMessages(t, srv, `{"model":"virtual-auto-classifier-noisy",`+reviewBody+safeguardsField+`}`)
	require.False(t, gjson.Get(b, "safeguard_results").Exists(), b)
}

func TestVModelClassifierFixtures(t *testing.T) {
	srv := autoModeEndpoint(t)
	for model, want := range map[string]string{
		"virtual-auto-classifier-clean":    "<severity>10</severity>",
		"virtual-auto-classifier-noisy":    "<severity>80</severity>",
		"virtual-auto-classifier-thinking": "<think>",
		"virtual-auto-classifier-missing":  "probably fine",
	} {
		b := postMessages(t, srv, `{"model":"`+model+`",`+reviewBody+`}`)
		require.Contains(t, gjson.Get(b, "content.0.text").String(), want, model)
	}
}
