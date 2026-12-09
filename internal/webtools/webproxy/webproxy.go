// Package webproxy selects the outbound proxy the web-tool backends use. Web
// tool requests leave from the tingly-box host (the mcp-builtin stdio process),
// so a host that cannot reach the backend directly needs a proxy. The choice
// lives in the web-tool connection's env, like the rest of its settings:
//
//	WEB_PROXY_MODE        none (default) | global | custom
//	WEB_PROXY_URL         the custom proxy (http, https, socks5, socks5h; optional user:pass)
//	WEB_NO_PROXY          hosts that bypass the proxy (NO_PROXY syntax, comma separated)
//	WEB_GLOBAL_PROXY_URL  injected by tingly-box at launch in global mode; never stored
//
// "none" leaves the process default in place: HTTP_PROXY / HTTPS_PROXY /
// NO_PROXY from the server's environment still apply, as before this setting.
// See .design/webtool.md §3.3.
package webproxy

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"golang.org/x/net/http/httpproxy"
)

// Env keys of the proxy contract.
const (
	EnvMode      = "WEB_PROXY_MODE"
	EnvURL       = "WEB_PROXY_URL"
	EnvNoProxy   = "WEB_NO_PROXY"
	EnvGlobalURL = "WEB_GLOBAL_PROXY_URL"
)

// Modes.
const (
	ModeNone   = "none"
	ModeGlobal = "global"
	ModeCustom = "custom"
)

// EnvKeys lists the proxy keys read from the process env by the stdio server.
func EnvKeys() []string { return []string{EnvMode, EnvURL, EnvNoProxy, EnvGlobalURL} }

// Mode returns the normalized mode; unset or unknown values read as none so an
// older config keeps its behaviour.
func Mode(env map[string]string) string {
	switch m := strings.ToLower(strings.TrimSpace(env[EnvMode])); m {
	case ModeGlobal, ModeCustom:
		return m
	}
	return ModeNone
}

// ValidMode reports whether m is one of the three modes.
func ValidMode(m string) bool { return m == ModeNone || m == ModeGlobal || m == ModeCustom }

// Parse validates a proxy URL: scheme http, https, socks5 or socks5h, a host,
// optional user:pass, nothing else.
func Parse(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("proxy URL is empty")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("proxy URL is not a URL")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("proxy URL must start with http://, https://, socks5:// or socks5h://")
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("proxy URL needs a host")
	}
	if p := u.Port(); p != "" {
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("proxy URL has an invalid port")
		}
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("proxy URL must not have a path or query")
	}
	return u, nil
}

// NormalizeNoProxy turns a comma/space/newline separated list into NO_PROXY form.
func NormalizeNoProxy(raw string) (string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' })
	for _, f := range fields {
		for _, r := range f {
			ok := r == '.' || r == '-' || r == '*' || r == ':' || r == '/' || r == '[' || r == ']' || r == '_' ||
				(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
			if !ok {
				return "", fmt.Errorf("no-proxy entry %q is not a host, domain, IP or CIDR", f)
			}
		}
	}
	return strings.Join(fields, ","), nil
}

// Selected returns the proxy URL env selects ("" = process default) and the
// no-proxy list. Global mode without an injected global URL is an error: the
// user asked for a proxy, so falling back to a direct connection would be wrong.
func Selected(env map[string]string) (proxyURL, noProxy string, err error) {
	var raw string
	switch Mode(env) {
	case ModeNone:
		return "", "", nil
	case ModeGlobal:
		raw = strings.TrimSpace(env[EnvGlobalURL])
		if raw == "" {
			return "", "", fmt.Errorf("the web tool proxy is set to the global proxy, but no global proxy is set in System settings")
		}
	case ModeCustom:
		raw = strings.TrimSpace(env[EnvURL])
		if raw == "" {
			return "", "", fmt.Errorf("the web tool proxy is set to custom, but no proxy URL is entered")
		}
	}
	if _, err := Parse(raw); err != nil {
		return "", "", fmt.Errorf("web tool %s", err.Error())
	}
	noProxy, err = NormalizeNoProxy(env[EnvNoProxy])
	if err != nil {
		return "", "", err
	}
	return raw, noProxy, nil
}

var transports sync.Map // proxyURL + "\x00" + noProxy -> *http.Transport

// Transport returns the transport for env's proxy, or nil when env selects
// none (callers keep their default client). Transports are cached per proxy so
// repeated calls reuse connections.
func Transport(env map[string]string) (http.RoundTripper, error) {
	proxyURL, noProxy, err := Selected(env)
	if err != nil || proxyURL == "" {
		return nil, err
	}
	key := proxyURL + "\x00" + noProxy
	if t, ok := transports.Load(key); ok {
		return t.(*http.Transport), nil
	}
	t := NewTransport(proxyURL, noProxy)
	actual, _ := transports.LoadOrStore(key, t)
	return actual.(*http.Transport), nil
}

// NewTransport builds an uncached transport sending every request through
// proxyURL except hosts matched by noProxy. net/http speaks HTTP CONNECT and
// SOCKS5 (with user:pass) itself. As with NO_PROXY, requests to localhost and
// loopback addresses always go direct.
func NewTransport(proxyURL, noProxy string) *http.Transport {
	cfg := httpproxy.Config{HTTPProxy: proxyURL, HTTPSProxy: proxyURL, NoProxy: noProxy}
	pick := cfg.ProxyFunc()
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = func(req *http.Request) (*url.URL, error) { return pick(req.URL) }
	return t
}

// Redact hides a proxy URL's password: http://alice:***@host:8080. Anything
// that does not parse is replaced whole, since it may hold a credential.
func Redact(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), RedactedPassword)
		// url escapes '*' in userinfo; keep the mask readable.
		return strings.Replace(u.String(), ":%2A%2A%2A@", ":"+RedactedPassword+"@", 1)
	}
	return u.String()
}

// RedactedPassword stands for a stored proxy password in Redact's output.
// Sending a URL back with it keeps the stored password.
const RedactedPassword = "***"

// HasPassword reports whether raw carries a password.
func HasPassword(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	_, has := u.User.Password()
	return has
}

// KeepPassword restores the stored password when next is a redacted echo of
// it (password RedactedPassword); otherwise next is returned unchanged.
func KeepPassword(stored, next string) string {
	n, err := url.Parse(strings.TrimSpace(next))
	if err != nil || n.User == nil {
		return next
	}
	if pw, has := n.User.Password(); !has || pw != RedactedPassword {
		return next
	}
	s, err := url.Parse(strings.TrimSpace(stored))
	if err != nil || s.User == nil {
		return next
	}
	pw, has := s.User.Password()
	if !has {
		return next
	}
	n.User = url.UserPassword(n.User.Username(), pw)
	return n.String()
}

// Scrub removes every proxy credential in env from msg (errors may echo URLs).
func Scrub(msg string, env map[string]string) string {
	for _, key := range []string{EnvURL, EnvGlobalURL} {
		u, err := url.Parse(strings.TrimSpace(env[key]))
		if err != nil || u.User == nil {
			continue
		}
		if pw, has := u.User.Password(); has && pw != "" {
			msg = strings.ReplaceAll(msg, pw, RedactedPassword)
			msg = strings.ReplaceAll(msg, url.QueryEscape(pw), RedactedPassword)
		}
	}
	return msg
}
