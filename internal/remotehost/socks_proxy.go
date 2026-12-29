package remotehost

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
)

// normalizeProxyURL trims the proxy address and reads a bare host:port as
// socks5://host:port, so the field takes just an address.
func normalizeProxyURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "socks5://" + raw
	}
	return raw
}

// validateProxyURL accepts a SOCKS5 proxy address, socks5://host[:port],
// checked with tingly-ssh's own rules so a host that saves is one the client
// accepts. Proxy authentication is not supported: the address carries no
// user or password.
func validateProxyURL(raw string) error {
	if raw == "" {
		return nil
	}
	// Any '@' means credentials, even when the URL does not parse.
	if u, err := url.Parse(raw); strings.Contains(raw, "@") || (err == nil && u.User != nil) {
		return fmt.Errorf("proxy_url: proxy authentication is not supported; enter socks5://host:port")
	}
	probe := &sshclient.Config{
		Host: "probe", Port: 22, Username: "probe", Password: "probe",
		HostKeyPolicy: sshclient.HostKeyPolicyInsecure,
		ProxyURL:      raw,
	}
	if err := probe.Validate(); err != nil {
		return fmt.Errorf("proxy_url: %s", err.Error())
	}
	return nil
}
