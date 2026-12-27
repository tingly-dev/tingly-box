package remotehost

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
)

// validateProxyURL checks SSHAuth.ProxyURL with tingly-ssh's own rules
// (socks5 only, host required, no password in the URL), so a host that saves
// is one the client accepts.
func validateProxyURL(raw string) error {
	if raw == "" {
		return nil
	}
	probe := &sshclient.Config{
		Host: "probe", Port: 22, Username: "probe", Password: "probe",
		HostKeyPolicy: sshclient.HostKeyPolicyInsecure,
		ProxyURL:      raw,
	}
	if err := probe.Validate(); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "ProxyPassword") {
			msg = "the URL carries a password; enter it in the proxy password field"
		}
		return fmt.Errorf("proxy_url: %s", msg)
	}
	return nil
}

// proxyUser is the user named in a proxy URL, or "" (also for a bad URL).
func proxyUser(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return ""
	}
	return u.User.Username()
}

// ApplyProxyCredentials keeps the proxy password out of the stored URL: one
// typed into the URL (socks5://user:pass@host) moves to sec, password (the
// write-only form field) wins over it, an empty field keeps the stored one,
// and a URL with no user (or no proxy) drops a stored password.
func ApplyProxyCredentials(ssh *SSHAuth, sec *Secret, password string) {
	ssh.ProxyURL = strings.TrimSpace(ssh.ProxyURL)
	if u, err := url.Parse(ssh.ProxyURL); err == nil && u.User != nil {
		if inURL, ok := u.User.Password(); ok {
			u.User = url.User(u.User.Username())
			ssh.ProxyURL = u.String()
			if password == "" {
				password = inURL
			}
		}
	}
	if password != "" {
		sec.ProxyPassword = password
	}
	if proxyUser(ssh.ProxyURL) == "" {
		sec.ProxyPassword = ""
	}
}
