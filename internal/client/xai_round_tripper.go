package client

import (
	"net/http"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The compatibility identity belongs to the inference client, independently
// of OAuth token acquisition and any locally installed grok binary.
const xaiClientVersion = "1.0.106" // https://x.ai/cli/stable; cli-chat-proxy requires >=1.0.13

// xaiRoundTripper layers Grok CLI impersonation headers on an inner
// transport for cli-chat-proxy.grok.com. The SDK sets Authorization Bearer.
type xaiRoundTripper struct {
	http.RoundTripper
}

func newXAIRoundTripper(inner http.RoundTripper) *xaiRoundTripper {
	return &xaiRoundTripper{RoundTripper: inner}
}

func (t *xaiRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	version := xaiClientVersion
	if override := typ.GetRuleFlags(req.Context()).GrokCLIVersion; override != "" && typ.ValidateGrokCLIVersion(override) == nil {
		version = override
	}
	req.Header.Set("X-XAI-Token-Auth", "xai-grok-cli")
	req.Header.Set("x-grok-client-version", version)
	req.Header.Set("x-grok-client-identifier", "grok-shell")
	req.Header.Set("x-authenticateresponse", "authenticate-response")
	req.Header.Set("User-Agent", "grok-shell/"+version)

	return t.RoundTripper.RoundTrip(req)
}
