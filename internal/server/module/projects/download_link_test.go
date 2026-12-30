package projects

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// downloadLinkEngine is the auth chain Projects' routes run behind: user
// auth (a fake that wants "Bearer good") that also takes a download link, in
// front of two download routes and one that is not a download.
func downloadLinkEngine(t *testing.T, s *downloadSigner) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	userAuth := func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer good" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Next()
	}
	h := &Handler{links: s}
	e := gin.New()
	g := e.Group("/api/v1", s.auth(userAuth))
	echo := func(c *gin.Context) { c.String(http.StatusOK, c.Request.URL.RawQuery) }
	g.GET("/projects/:id/library/file", echo)
	g.GET("/projects/:id/library/archive", echo)
	g.GET("/projects/:id/dirs/file", echo)
	g.GET("/projects/threads/:id/attachments/file", echo)
	g.DELETE("/projects/:id/library/file", echo)
	g.GET("/projects/:id/library/tree", echo)
	g.POST("/projects/download-links", h.createDownloadLink)
	return e
}

func doReq(e *gin.Engine, method, target, auth string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func issue(t *testing.T, e *gin.Engine, target string) string {
	t.Helper()
	body, _ := json.Marshal(DownloadLinkRequest{URL: target})
	w := doReq(e, http.MethodPost, "/api/v1/projects/download-links", "Bearer good", body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out DownloadLinkResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, 60, out.ExpiresIn)
	return out.URL
}

func TestDownloadLinkStandsInForTheTokenOnThatFileOnly(t *testing.T) {
	s := newDownloadSigner()
	e := downloadLinkEngine(t, s)
	target := "/api/v1/projects/p1/library/file?path=" + url.QueryEscape("outputs/季度报告.pdf")

	// No token, no link: refused, as before.
	assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodGet, target, "", nil).Code)
	// Issuing a link needs the token.
	body, _ := json.Marshal(DownloadLinkRequest{URL: target})
	assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodPost, "/api/v1/projects/download-links", "", body).Code)

	link := issue(t, e, target)
	w := doReq(e, http.MethodGet, link, "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "path="+url.QueryEscape("outputs/季度报告.pdf"), w.Body.String(), "the handler never sees the link's own parameters")
	assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))

	u, _ := url.Parse(link)
	q := u.Query()
	swap := func(k, v string) string {
		qq := url.Values{}
		for key, vs := range q {
			qq[key] = append([]string(nil), vs...)
		}
		qq.Set(k, v)
		return u.Path + "?" + qq.Encode()
	}
	for name, bad := range map[string]string{
		"another file":       swap("path", "outputs/other.pdf"),
		"a traversal":        swap("path", "../../etc/passwd"),
		"an extra parameter": link + "&host=h1",
		"a later expiry":     swap(dlExpParam, "99999999999"),
		"a forged signature": swap(dlSigParam, "AAAA"),
		"another project":    "/api/v1/projects/p2/library/file?" + q.Encode(),
		"a second signature": link + "&" + dlSigParam + "=x",
	} {
		assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodGet, bad, "", nil).Code, name)
	}
	// The same URL for another method, or a route that is not a download.
	assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodDelete, link, "", nil).Code)
	tree := "/api/v1/projects/p1/library/tree?path=outputs"
	sig, _ := s.sign("/api/v1/projects/p1/library/file?path=outputs")
	su, _ := url.Parse(sig)
	assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodGet, tree+"&"+dlExpParam+"="+su.Query().Get(dlExpParam)+"&"+dlSigParam+"="+su.Query().Get(dlSigParam), "", nil).Code)

	// The token still works with or without the link's parameters.
	assert.Equal(t, http.StatusOK, doReq(e, http.MethodGet, target, "Bearer good", nil).Code)
}

func TestDownloadLinkExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := newDownloadSigner()
	s.now = func() time.Time { return now }
	e := downloadLinkEngine(t, s)
	link := issue(t, e, "/api/v1/projects/threads/t1/attachments/file?path=uploads%2Fabc")
	now = now.Add(59 * time.Second)
	assert.Equal(t, http.StatusOK, doReq(e, http.MethodGet, link, "", nil).Code)
	now = now.Add(2 * time.Second)
	assert.Equal(t, http.StatusUnauthorized, doReq(e, http.MethodGet, link, "", nil).Code)
}

func TestDownloadLinkIsOnlyIssuedForDownloads(t *testing.T) {
	s := newDownloadSigner()
	e := downloadLinkEngine(t, s)
	for _, ok := range []string{
		"/api/v1/projects/p1/library/file?path=a.md",
		"/api/v1/projects/p1/library/archive?path=outputs",
		"/api/v1/projects/h1~p1/library/archive",
		"/api/v1/projects/threads/t1/attachments/file?path=uploads%2Fx",
		"/api/v1/projects/p1/dirs/file?path=0%2FREADME.md",
	} {
		issue(t, e, ok)
	}
	for _, bad := range []string{
		"",
		"/api/v1/projects/p1/library/tree?path=a",
		"/api/v1/projects/p1/dirs/tree?path=0",
		"/api/v1/projects/p1",
		"/api/v1/settings",
		"https://evil.example/api/v1/projects/p1/library/file?path=a",
		"//evil.example/api/v1/projects/p1/library/file",
		"/api/v1/projects/p1/../p2/library/file",
		"/api/v1/projects/p1/library/file/../../x",
		"api/v1/projects/p1/library/file",
		"/api/v1/projects/p1/library/file#frag",
	} {
		body, _ := json.Marshal(DownloadLinkRequest{URL: bad})
		assert.Equal(t, http.StatusBadRequest, doReq(e, http.MethodPost, "/api/v1/projects/download-links", "Bearer good", body).Code, bad)
	}
}

func TestDownloadLinksDoNotOutliveTheProcess(t *testing.T) {
	a, b := newDownloadSigner(), newDownloadSigner()
	link, ok := a.sign("/api/v1/projects/p1/library/file?path=a.md")
	require.True(t, ok)
	assert.Equal(t, http.StatusOK, doReq(downloadLinkEngine(t, a), http.MethodGet, link, "", nil).Code)
	assert.Equal(t, http.StatusUnauthorized, doReq(downloadLinkEngine(t, b), http.MethodGet, link, "", nil).Code)
}
