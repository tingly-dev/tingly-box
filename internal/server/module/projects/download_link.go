package projects

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
)

// Download links let the browser fetch a Projects file with a plain link
// (<a href download>) instead of fetch-to-blob. A plain link cannot carry the
// Authorization header, and fetch-to-blob holds the whole file in memory and
// shows nothing until the last byte arrives. So an authenticated client asks
// for a link to one file; the link carries a short-lived signature bound to
// that exact path and query, for GET and HEAD only, and stands in for the
// user token on that one request. The file route's own checks (library
// boundary, symlinks, thread access) still run as for any other request.

// downloadLinkTTL bounds how long a link can start a download. The client
// asks for it just before following it; a download already started is not
// cut off when it expires.
const downloadLinkTTL = 60 * time.Second

const (
	dlExpParam = "dl_exp"
	dlSigParam = "dl_sig"
)

// downloadRoutes are the routes a download link may be issued for: Projects'
// file and archive downloads, nothing that lists, writes or answers JSON.
// A new download route (another view's file download) is added here.
var downloadRoutes = []*regexp.Regexp{
	regexp.MustCompile(`^/api/v1/projects/threads/[^/]+/attachments/file$`),
	regexp.MustCompile(`^/api/v1/projects/[^/]+/library/(file|archive)$`),
}

func isDownloadRoute(p string) bool {
	if strings.Contains(p, "..") || strings.Contains(p, "//") {
		return false
	}
	for _, re := range downloadRoutes {
		if re.MatchString(p) {
			return true
		}
	}
	return false
}

// downloadSigner signs and checks download links with a key that lives only
// in this process: a restart invalidates every link.
type downloadSigner struct {
	key []byte
	now func() time.Time
}

func newDownloadSigner() *downloadSigner {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("projects: no randomness for download links: " + err.Error())
	}
	return &downloadSigner{key: key, now: time.Now}
}

// canonical is what a signature covers: the path and the query without the
// link's own parameters, in a fixed order.
func canonical(path string, q url.Values, exp string) string {
	rest := url.Values{}
	for k, v := range q {
		if k != dlExpParam && k != dlSigParam {
			rest[k] = v
		}
	}
	return path + "\n" + rest.Encode() + "\n" + exp
}

func (s *downloadSigner) mac(msg string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// sign returns the link for target (a path with its query, as the client
// would fetch it), or false when target is not a download route.
func (s *downloadSigner) sign(target string) (string, bool) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || !isDownloadRoute(u.Path) {
		return "", false
	}
	q := u.Query()
	exp := strconv.FormatInt(s.now().Add(downloadLinkTTL).Unix(), 10)
	q.Del(dlExpParam)
	q.Del(dlSigParam)
	sig := base64.RawURLEncoding.EncodeToString(s.mac(canonical(u.Path, q, exp)))
	q.Set(dlExpParam, exp)
	q.Set(dlSigParam, sig)
	return u.Path + "?" + q.Encode(), true
}

// verify reports whether r carries a valid download link. On success the
// link's parameters are taken off the request, so the handlers (and the
// remote-host gateway, which forwards the query) never see them.
func (s *downloadSigner) verify(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	q := r.URL.Query()
	exp, sig := q.Get(dlExpParam), q.Get(dlSigParam)
	if exp == "" || sig == "" || len(q[dlExpParam]) != 1 || len(q[dlSigParam]) != 1 || !isDownloadRoute(r.URL.Path) {
		return false
	}
	expAt, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || s.now().Unix() > expAt {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(canonical(r.URL.Path, q, exp))) {
		return false
	}
	q.Del(dlExpParam)
	q.Del(dlSigParam)
	r.URL.RawQuery = q.Encode()
	return true
}

// auth is user auth that also takes a valid download link.
func (s *downloadSigner) auth(userAuth gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.verify(c.Request) {
			// The link is a credential in the URL: keep the answer out of
			// shared caches and the link out of any Referer.
			c.Header("Cache-Control", "private, no-store")
			c.Header("Referrer-Policy", "no-referrer")
			c.Next()
			return
		}
		userAuth(c)
	}
}

// DownloadLinkRequest names the file to link to.
type DownloadLinkRequest struct {
	// URL is the download as the client would fetch it: a path under
	// /api/v1/projects with its query, e.g.
	// /api/v1/projects/threads/<id>/attachments/file?path=uploads/<name>.
	URL string `json:"url" binding:"required"`
}

// DownloadLinkResponse is the link to follow.
type DownloadLinkResponse struct {
	// URL is the same path and query plus a signature good for one minute.
	URL string `json:"url"`
	// ExpiresIn is how many seconds the link can start a download.
	ExpiresIn int `json:"expires_in"`
}

func (h *Handler) createDownloadLink(c *gin.Context) {
	var req DownloadLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "url is required")
		return
	}
	link, ok := h.links.sign(req.URL)
	if !ok {
		apierr.Message(c, http.StatusBadRequest, "not a Projects download")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, DownloadLinkResponse{URL: link, ExpiresIn: int(downloadLinkTTL / time.Second)})
}
