package configapply

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/config"
)

// manualBaseURL is the gateway address a manual config (the copy-paste
// snippets and scripts) points at. Apply writes files on the server's machine
// and uses its listen address (Config.LocalBaseURL); a manual config is used
// wherever the user copies it, so the page sends the address the browser
// reached tb at. Empty falls back to the listen address. It is pasted into
// shell / PowerShell scripts, TOML and YAML, so only a plain http(s) URL is
// accepted: a host name or IP, an optional port and a simple path.
func manualBaseURL(cfg *config.Config, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cfg.LocalBaseURL(), nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!plainHostPort.MatchString(u.Host) || !plainPath.MatchString(u.Path) {
		return "", fmt.Errorf("baseUrl must be an http(s) URL like https://host:port, got %q", raw)
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), nil
}

var (
	// plainHostPort is a host name, an IPv4 address or a bracketed IPv6
	// address, with an optional port.
	plainHostPort = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:.]+\])(?::[0-9]{1,5})?$`)
	plainPath     = regexp.MustCompile(`^[A-Za-z0-9/._~-]*$`)
)
