// Package etag serves management-API JSON a browser can revalidate.
//
// A handful of reads are sent on every page load but rarely change (teams,
// scenario descriptors, the MCP config, the provider catalog). Each response
// carries a content-hash ETag and a Cache-Control that lets the browser keep
// the body but ask the server before reusing it, so an unchanged resource
// costs a 304 with no body instead of a re-download.
package etag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// cacheControl lets a private cache (the browser) store the body, but requires
// it to revalidate with the ETag before every reuse. `private` keeps shared
// caches (a reverse proxy) from storing these per-user responses.
const cacheControl = "private, no-cache"

// JSON writes v as the response body. On 200 the body is hashed into an ETag;
// when the request's If-None-Match already names that tag, it answers 304 Not
// Modified and writes no body. Other statuses are passed through unchanged and
// never carry an ETag, so failures are not cached.
func JSON(c *gin.Context, status int, v any) {
	if status != http.StatusOK {
		c.JSON(status, v)
		return
	}

	body, err := json.Marshal(v)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	tag := tag(body)
	h := c.Writer.Header()
	h.Set("Cache-Control", cacheControl)
	h.Set("ETag", tag)
	if match(c.GetHeader("If-None-Match"), tag) {
		c.Status(http.StatusNotModified)
		return
	}

	h.Set("Content-Type", "application/json; charset=utf-8")
	c.Writer.WriteHeader(status)
	_, _ = c.Writer.Write(body)
}

// tag is the quoted, strong ETag of body: the first 16 bytes of its SHA-256.
func tag(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// match reports whether If-None-Match names tag, or is `*`. The W/ prefix is
// ignored on both sides: a proxy that compressed the body may have weakened
// the tag, and If-None-Match is defined to compare weakly (RFC 9110 §13.1.2).
func match(ifNoneMatch, tag string) bool {
	header := strings.TrimSpace(ifNoneMatch)
	if header == "" {
		return false
	}
	if header == "*" {
		return true
	}
	want := strings.TrimPrefix(tag, "W/")
	for _, candidate := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(candidate), "W/") == want {
			return true
		}
	}
	return false
}
