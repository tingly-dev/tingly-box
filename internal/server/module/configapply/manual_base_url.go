package configapply

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/config"
)

// manualBaseURL is the gateway address a manual config (the copy-paste
// snippets and scripts) points at. Apply writes files on the server's machine
// and uses its listen address (Config.LocalBaseURL); a manual config is used
// wherever the user copies it, so the page sends the address the browser
// reached tb at. Empty falls back to the listen address. Only an http(s) URL
// with a host is accepted, since it is pasted into scripts.
func manualBaseURL(cfg *config.Config, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cfg.LocalBaseURL(), nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("baseUrl must be an http(s) URL like https://host:port, got %q", raw)
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/"), nil
}
