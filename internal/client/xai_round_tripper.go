package client

import (
	"net/http"

	"github.com/tingly-dev/tingly-box/ai/oauth"
)

// xaiRoundTripper layers Grok CLI impersonation headers on an inner
// transport for cli-chat-proxy.grok.com. The Authorization Bearer is set by
// the OpenAI SDK; inference and billing share oauth.SetXAICLIHeaders.
type xaiRoundTripper struct {
	http.RoundTripper
}

func newXAIRoundTripper(inner http.RoundTripper) *xaiRoundTripper {
	return &xaiRoundTripper{RoundTripper: inner}
}

func (t *xaiRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	oauth.SetXAICLIHeaders(req.Header)

	return t.RoundTripper.RoundTrip(req)
}
