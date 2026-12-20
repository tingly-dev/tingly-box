package module

import (
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// ServeDownload sends an already opened file as an attachment, with range and
// conditional requests. It serves the handle it is given instead of opening a
// path again (as gin's FileAttachment does), so whatever access checks were
// made when the file was opened still hold. The type comes from the extension
// and nosniff is set, so the browser never guesses a document type for it.
// name is what the file is saved as, which is not always the name it is stored
// under.
func ServeDownload(c *gin.Context, f *os.File, info fs.FileInfo, name string) {
	ctype := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	c.Header("Content-Type", ctype)
	c.Header("Content-Disposition", ContentDisposition(name))
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), f)
}

// ContentDisposition is the attachment header that saves a download as name,
// in every browser: a plain filename="…" that is ASCII only, for clients that
// read nothing else, and, when the name is more than that (Chinese, accents,
// characters a quoted string cannot hold), filename*=UTF-8''… with the name
// percent-encoded (RFC 6266 / RFC 5987), which a browser prefers. Control
// characters (CR/LF included), quotes, backslashes and path separators never
// reach the header; an empty name is saved as "download".
func ContentDisposition(name string) string {
	name = cleanDownloadName(name)
	fallback := asciiFallback(name)
	h := `attachment; filename="` + fallback + `"`
	if fallback != name {
		h += "; filename*=UTF-8''" + rfc5987Encode(name)
	}
	return h
}

// cleanDownloadName drops what a file name must not carry in a header or on
// a disk: control characters, path separators, invalid UTF-8.
func cleanDownloadName(name string) string {
	name = strings.ToValidUTF8(name, "")
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029:
		case r == '/' || r == '\\':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "download"
	}
	return out
}

// asciiFallback is name with every character a quoted header value cannot
// safely hold replaced by '_', keeping the extension readable.
func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r < 0x7f && r != '"' && r != '\\' && r != '%' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// rfc5987Encode percent-encodes s as an RFC 5987 ext-value: every byte but
// attr-char (ALPHA / DIGIT / "!#$&+-.^_`|~").
func rfc5987Encode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
