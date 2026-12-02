package client

import (
	"net/http"
)

// The compatibility identity belongs to the inference client, independently
// of OAuth token acquisition and any locally installed grok binary.
const (
	xaiClientVersion = "1.0.98" // cli-chat-proxy requires >=1.0.13
	xaiUserAgent     = "grok-shell/" + xaiClientVersion
)

// xaiRoundTripper layers Grok CLI impersonation headers on an inner
// transport for cli-chat-proxy.grok.com. The SDK sets Authorization Bearer.
type xaiRoundTripper struct {
	http.RoundTripper
}

func newXAIRoundTripper(inner http.RoundTripper) *xaiRoundTripper {
	return &xaiRoundTripper{RoundTripper: inner}
}

func (t *xaiRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("X-XAI-Token-Auth", "xai-grok-cli")
	req.Header.Set("x-grok-client-version", xaiClientVersion)
	req.Header.Set("x-grok-client-identifier", "grok-shell")
	req.Header.Set("x-authenticateresponse", "authenticate-response")
	req.Header.Set("User-Agent", xaiUserAgent)

	return t.RoundTripper.RoundTrip(req)
}
