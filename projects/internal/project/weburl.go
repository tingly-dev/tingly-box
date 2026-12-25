package project

import (
	"context"
	"net/url"
	"strings"
)

// RemoteURL is the web page of the repository at root: its origin remote, else
// the first one configured, as WebURL makes it. One git call, reading config
// only (no network); empty when there is no remote or no page for it.
func RemoteURL(ctx context.Context, root string) string {
	out, err := Run(ctx, root, "config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil {
		return ""
	}
	first := ""
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if key == "remote.origin.url" {
			return WebURL(value)
		}
		if first == "" {
			first = value
		}
	}
	return WebURL(first)
}

// WebURL turns a remote URL into the repository's web page:
// git@github.com:org/repo.git, ssh://git@github.com/org/repo.git and
// https://token@github.com/org/repo.git are all https://github.com/org/repo.
// GitLab, Gitea and other hosts follow the same shape. Credentials, query and
// fragment never survive. Anything whose page is not clear is empty: local
// paths, file://, ssh on a port of its own (the web server is elsewhere), ssh
// host aliases, a path that is not owner/repo.
func WebURL(remote string) string {
	remote = strings.TrimSpace(remote)
	scheme, host, path := "https", "", ""
	if !strings.Contains(remote, "://") {
		// scp-like [user@]host:path; a path from / is a directory on the
		// server, not a page.
		p, ok := SplitRemote(remote)
		if !ok || strings.HasPrefix(p.Path, "/") {
			return ""
		}
		host, path = p.Host, p.Path
	} else {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		switch strings.ToLower(u.Scheme) {
		case "https", "http":
			// Served over the web already: keep its scheme and port.
			scheme, host = strings.ToLower(u.Scheme), u.Host
		case "ssh", "git+ssh", "ssh+git", "git":
			standard := "22"
			if strings.ToLower(u.Scheme) == "git" {
				standard = "9418"
			}
			if p := u.Port(); p != "" && p != standard {
				return ""
			}
			host = u.Hostname()
		default:
			return ""
		}
		path = u.Path
	}
	host = strings.ToLower(host)
	if !webHost(host) {
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	segments := strings.Split(path, "/")
	if len(segments) < 2 {
		return ""
	}
	for _, s := range segments {
		if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "~") || strings.ContainsAny(s, "\\@?#% \t") {
			return ""
		}
	}
	return scheme + "://" + host + "/" + path
}

// webHost is a host a browser can open: a dotted name whose last label is a
// real top-level domain (letters only, so ssh aliases like github.com-work
// are not), or an IPv4 address, with an optional port. Azure DevOps's ssh
// hosts take another path to the page, so they have none here.
func webHost(host string) bool {
	name := host
	if h, port, ok := strings.Cut(host, ":"); ok {
		if port == "" || strings.Trim(port, "0123456789") != "" {
			return false
		}
		name = h
	}
	if name == "ssh.dev.azure.com" || name == "vs-ssh.visualstudio.com" {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	tld := labels[len(labels)-1]
	if strings.Trim(tld, "0123456789") == "" {
		return len(labels) == 4 // IPv4
	}
	return strings.Trim(tld, "abcdefghijklmnopqrstuvwxyz") == "" || strings.HasPrefix(tld, "xn--")
}

// RemoteParts is a git remote URL taken apart: its host and path, and whether
// git reaches it over SSH (so the host may be an alias in ~/.ssh/config).
type RemoteParts struct {
	Host, Path string
	SSH        bool
}

// SplitRemote takes a remote URL apart the way git reads it: a URL with a
// scheme git speaks to GitHub with, or the scp-like [user@]host:path. A local
// path, file://, or a transport helper (ext::, …) is not a GitHub remote.
func SplitRemote(remote string) (RemoteParts, bool) {
	remote = strings.TrimSpace(remote)
	if scheme, _, ok := strings.Cut(remote, "://"); ok {
		u, err := url.Parse(remote)
		if err != nil {
			return RemoteParts{}, false
		}
		switch strings.ToLower(scheme) {
		case "https", "http", "git":
			return RemoteParts{Host: u.Hostname(), Path: u.Path}, true
		case "ssh", "git+ssh", "ssh+git":
			return RemoteParts{Host: u.Hostname(), Path: u.Path, SSH: true}, true
		}
		return RemoteParts{}, false
	}
	// scp-like: a colon before any slash (git's own rule), and not a helper's "::".
	colon := strings.Index(remote, ":")
	if colon <= 0 || strings.Contains(remote[:colon], "/") || strings.HasPrefix(remote[colon:], "::") {
		return RemoteParts{}, false
	}
	host := remote[:colon]
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	return RemoteParts{Host: host, Path: remote[colon+1:], SSH: true}, true
}
