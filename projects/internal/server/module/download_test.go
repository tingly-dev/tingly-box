package module

import (
	"mime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContentDispositionSavesUnderTheRealName(t *testing.T) {
	for _, tc := range []struct{ name, header, saved string }{
		{"report.pdf", `attachment; filename="report.pdf"`, "report.pdf"},
		{"my file (1).txt", `attachment; filename="my file (1).txt"`, "my file (1).txt"},
		{"季度报告 v2.pdf", `attachment; filename="____ v2.pdf"; filename*=UTF-8''%E5%AD%A3%E5%BA%A6%E6%8A%A5%E5%91%8A%20v2.pdf`, "季度报告 v2.pdf"},
		{"Café.md", `attachment; filename="Caf_.md"; filename*=UTF-8''Caf%C3%A9.md`, "Café.md"},
		{`say "hi".txt`, `attachment; filename="say _hi_.txt"; filename*=UTF-8''say%20%22hi%22.txt`, `say "hi".txt`},
		{"100%.txt", `attachment; filename="100_.txt"; filename*=UTF-8''100%25.txt`, "100%.txt"},
		{"", `attachment; filename="download"`, "download"},
	} {
		h := ContentDisposition(tc.name)
		assert.Equal(t, tc.header, h, tc.name)
		_, params, err := mime.ParseMediaType(h)
		require.NoError(t, err, h)
		assert.Equal(t, tc.saved, params["filename"], h)
	}
}

func TestContentDispositionCannotBeBrokenOutOf(t *testing.T) {
	for _, name := range []string{
		"a\r\nSet-Cookie: x=1.txt",
		"a\"; filename=\"evil.exe",
		"..\\..\\evil.bat",
		"../../etc/passwd",
		"a\x00b\x7f.txt",
		"a b.txt",
		"\xff\xfe.txt",
	} {
		h := ContentDisposition(name)
		assert.NotContains(t, h, "\r", name)
		assert.NotContains(t, h, "\n", name)
		assert.NotContains(t, h, "\x00", name)
		fallback := strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(h, `"; filename*=`, 2)[0], `attachment; filename="`), `"`)
		assert.NotContains(t, fallback, `"`, name)
		assert.NotContains(t, fallback, `\`, name)
		assert.NotContains(t, fallback, `/`, name)
		_, params, err := mime.ParseMediaType(h)
		require.NoError(t, err, h)
		assert.NotContains(t, params["filename"], "/", name)
		assert.NotContains(t, params["filename"], `\`, name)
		assert.Len(t, params, 1, "one filename parameter only: %s", h)
	}
}
