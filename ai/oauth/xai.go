package oauth

import "net/http"

// XAICLIVersion is the Grok Build compatibility version sent by Tingly Box,
// independent of any locally installed grok binary. The proxy requires >=1.0.13.
const XAICLIVersion = "1.0.98"

// SetXAICLIHeaders keeps inference and billing on the same CLI identity.
func SetXAICLIHeaders(header http.Header) {
	header.Set("X-XAI-Token-Auth", "xai-grok-cli")
	header.Set("x-grok-client-version", XAICLIVersion)
	header.Set("x-grok-client-identifier", "grok-shell")
}
