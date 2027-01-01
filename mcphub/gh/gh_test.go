package gh

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeGH writes a gh that records its arguments and stdin and answers with
// stdout, exiting with code.
func fakeGH(t *testing.T, stdout, stderr string, code int) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	bin, log = filepath.Join(dir, "gh"), filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\ncat >> " + log + "\nprintf '%s' '" + stdout + "'\nprintf '%s' '" + stderr + "' >&2\nexit " + string(rune('0'+code)) + "\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
	return bin, log
}

func TestAPISendsTheRequestAndDecodesTheAnswer(t *testing.T) {
	bin, log := fakeGH(t, `{"login":"octo"}`, "", 0)
	var out struct{ Login string }
	require.NoError(t, Runner{Bin: bin}.API(context.Background(), "POST", "repos/a/b/issues", map[string]string{"title": "x"}, &out))
	assert.Equal(t, "octo", out.Login)
	b, _ := os.ReadFile(log)
	assert.Contains(t, string(b), "api -X POST --input - repos/a/b/issues")
	assert.Contains(t, string(b), `"title":"x"`)
}

func TestAPIFailuresAreRedactedAndUnavailableWhenNotSignedIn(t *testing.T) {
	bin, _ := fakeGH(t, "", "boom ghp_abcdefghijklmnopqrstuvwxyz0123", 1)
	err := Runner{Bin: bin}.API(context.Background(), "GET", "user", nil, nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "ghp_abcdef")
	assert.Contains(t, err.Error(), "GitHub GET user")

	bin, _ = fakeGH(t, "", "To get started with GitHub CLI, please run: gh auth login", 1)
	assert.ErrorIs(t, Runner{Bin: bin}.API(context.Background(), "GET", "user", nil, nil), ErrUnavailable)

	assert.ErrorIs(t, Runner{Bin: filepath.Join(t.TempDir(), "nope")}.API(context.Background(), "GET", "user", nil, nil), ErrUnavailable)
}

func TestEscapePathEscapesEachSegmentAndRefusesDotSegments(t *testing.T) {
	got, err := EscapePath("docs/a b/c#d?.md")
	require.NoError(t, err)
	assert.Equal(t, "docs/a%20b/c%23d%3F.md", got)

	for _, bad := range []string{"../../../user", "a/./b", "a/.."} {
		_, err := EscapePath(bad)
		assert.Error(t, err, bad)
	}
}

func TestRedact(t *testing.T) {
	assert.Equal(t, "Authorization: Bearer [redacted]", Redact("Authorization: Bearer abc123"))
	assert.Equal(t, "https://github.com/x", Redact("https://user:pw@github.com/x"))
}
