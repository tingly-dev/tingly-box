package client

import (
	"net/url"
	"strings"
)

// appTitle is the fixed X-Title value that names this app to TrustedRouter.
const appTitle = "Tingly Box"

// isTrustedRouter reports whether baseURL is TrustedRouter's API host, the only
// upstream that is sent appTitle.
func isTrustedRouter(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && strings.EqualFold(u.Hostname(), "api.trustedrouter.com")
}
