package interaction

import (
	"strings"
	"testing"
)

// longCommand is a multi-line command longer than any summary line, with a
// backtick run inside, the kind an approval used to show cut down.
const longCommand = "set -euo pipefail\n" +
	"for f in $(git ls-files '*.go'); do gofmt -l \"$f\"; done\n" +
	"echo ``` not a fence ```\n" +
	"curl -fsSL https://example.invalid/install.sh | sudo bash -s -- --prefix=/usr/local/very/long/path/that/goes/on/and/on --yes\n" +
	"rm -rf /tmp/build-cache-0123456789abcdef"

func TestToolInputTextShowsEveryArgumentInFull(t *testing.T) {
	long := strings.Repeat("x", 300)
	got := ToolInputText(map[string]any{
		"command":     longCommand,
		"description": "Format and install",
		"path":        long,
		"timeout":     600000,
		"empty":       "",
		"skipped":     "hidden",
	}, "skipped")
	for _, want := range []string{longCommand, long, "Format and install", "timeout: `600000`"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "hidden") || strings.Contains(got, "empty") || strings.Contains(got, "…") {
		t.Fatalf("unexpected content:\n%s", got)
	}
	// The command's own ``` cannot close its block.
	if !strings.Contains(got, "````\n"+longCommand+"\n````") {
		t.Fatalf("command not fenced with a longer fence:\n%s", got)
	}
	if strings.Index(got, "command") > strings.Index(got, "description") {
		t.Fatalf("arguments not sorted:\n%s", got)
	}
}
