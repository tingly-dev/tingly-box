package remotehost

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A remote host's download reaches the page as the remote sent it: its name,
// length, range and nosniff, and the body as it comes.
func TestCopyResponseKeepsADownloadsHeaders(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusPartialContent,
		Header: http.Header{
			"Content-Type":           {"application/pdf"},
			"Content-Disposition":    {`attachment; filename="__.pdf"; filename*=UTF-8''%E6%8A%A5%E5%91%8A.pdf`},
			"Content-Length":         {"4"},
			"Content-Range":          {"bytes 0-3/100"},
			"Accept-Ranges":          {"bytes"},
			"X-Content-Type-Options": {"nosniff"},
			"Set-Cookie":             {"remote=1"},
		},
		Body: io.NopCloser(strings.NewReader("%PDF")),
	}
	w := httptest.NewRecorder()
	require.NoError(t, CopyResponse(w, resp))
	assert.Equal(t, http.StatusPartialContent, w.Code)
	for _, h := range []string{"Content-Type", "Content-Disposition", "Content-Length", "Content-Range", "Accept-Ranges", "X-Content-Type-Options"} {
		assert.Equal(t, resp.Header.Get(h), w.Header().Get(h), h)
	}
	assert.Empty(t, w.Header().Get("Set-Cookie"), "only the headers a page reads")
	assert.Equal(t, "%PDF", w.Body.String())
}
