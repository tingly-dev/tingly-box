// Package gh runs the host's own `gh` CLI as one REST call: the single place
// Tingly Box and Projects sign in to GitHub as the user. It knows nothing about
// repositories, issues or the host's data; callers build the path and decode
// the answer. Anything that may carry a credential goes through Redact before
// it becomes an error, a log line or a tool result.
package gh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Timeout bounds one gh call.
const Timeout = 60 * time.Second

// ErrUnavailable is gh missing or not signed in: the user's to fix, not the
// model's.
var ErrUnavailable = errors.New("GitHub is not available: gh is missing or not signed in on this machine (the user can run `gh auth login`)")

// Runner is the host's `gh`.
type Runner struct {
	// Bin is the gh executable; empty means "gh" on PATH.
	Bin string
}

// API runs one `gh api` request (a JSON body on stdin, no shell quoting, no
// GraphQL unless path is "graphql") and decodes the JSON answer into out.
func (g Runner) API(ctx context.Context, method, path string, body any, out any) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	bin := g.Bin
	if bin == "" {
		bin = "gh"
	}
	args := []string{"api", "-X", method}
	var in bytes.Buffer
	if body != nil {
		args = append(args, "--input", "-")
		if err := json.NewEncoder(&in).Encode(body); err != nil {
			return err
		}
	}
	args = append(args, path)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = &in
	// gh must never wait for a person.
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return ErrUnavailable
		}
		msg := Redact(strings.TrimSpace(stderr.String() + " " + stdout.String()))
		if strings.Contains(msg, "gh auth login") || strings.Contains(msg, "HTTP 401") {
			return ErrUnavailable
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("GitHub %s %s: %s", method, path, clip(msg, 600))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		return fmt.Errorf("GitHub %s %s: unreadable answer", method, path)
	}
	return nil
}

// EscapePath escapes a repository path (a file or a branch name) one segment
// at a time, keeping the slashes. A "." or ".." segment is refused: GitHub
// does not normalize them, and a path that climbs out of its repository is
// never what a caller meant.
func EscapePath(p string) (string, error) {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	for i, s := range segs {
		if s == "." || s == ".." {
			return "", fmt.Errorf("path %q has a %q segment", p, s)
		}
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/"), nil
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// tokenShapes are the strings that must never leave this process: GitHub's
// token formats, bearer headers and credentials inside URLs.
var tokenShapes = []*regexp.Regexp{
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`),
	regexp.MustCompile(`(?i)\b(authorization:?\s*(?:bearer|token)\s+)[^\s"']+`),
	regexp.MustCompile(`(?i)\b((?:gh|github)_token\s*[=:]\s*)[^\s"']+`),
	regexp.MustCompile(`(https?://)[^/@\s:]+(?::[^/@\s]*)?@`),
}

// Redact removes anything that looks like a credential from text that is about
// to become an error, a log line or a tool result.
func Redact(s string) string {
	s = tokenShapes[0].ReplaceAllString(s, "[redacted]")
	s = tokenShapes[1].ReplaceAllString(s, "${1}[redacted]")
	s = tokenShapes[2].ReplaceAllString(s, "${1}[redacted]")
	return tokenShapes[3].ReplaceAllString(s, "${1}")
}
