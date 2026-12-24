package remotehosts

// The gateway engine (.design/remote-hosts.md D14, .design/team-remote-hosts.md
// G1): one dispatcher for every API a remote host's ids can reach. An API is
// a route table and a policy for how ids travel; Projects and Team each give
// one. Dispatch is the same for both: a `<host>~<id>` path segment, or
// `?host=` on a route that names no entity, sends the request to that host
// when the route table opens the route to remote hosts.

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
)

// gatewayAPI is one API the gateway fronts.
type gatewayAPI struct {
	// routes classifies every route of the API ("METHOD /path/{param}").
	routes map[string]routeClass
	// prefix puts the host on the entity ids of a JSON answer.
	prefix func(c *gin.Context, host string, body []byte) []byte
	// keepBody: the route's JSON body is literal text, never stripped.
	keepBody func(fullPath string) bool
	// checkBody refuses a stripped JSON body (it has answered); nil accepts all.
	checkBody func(c *gin.Context, host string, body []byte) bool
	// check refuses a request before it goes out (it has answered).
	check func(c *gin.Context, host string, st remotehost.RemoteHostStatus) bool
	// passive: a read that uses an open connection but never opens or pins one.
	passive func(c *gin.Context, remotePath string) bool
	// remotePath maps a path to the one the host serves (older hosts).
	remotePath func(ctx context.Context, host, p string) string
	// refuse answers instead of relaying the host's response (it has answered).
	refuse func(c *gin.Context, resp *http.Response) bool
	// created runs on a 2xx JSON answer, before its ids are prefixed.
	created func(c *gin.Context, host string, raw []byte)
}

// dispatch sends a request naming a remote host to it and reports true; a
// request for this box reports false and is left to the caller.
func (h *Handler) dispatch(c *gin.Context, api *gatewayAPI) bool {
	host, remotePath, err := target(c.Request)
	if err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		c.Abort()
		return true
	}
	if host == "" {
		return false
	}
	// Only the API's own routes reach here (the gateway sits on their
	// group); each must be classified, and only forwardable ones go out.
	class := api.routes[c.Request.Method+" "+routePattern(c.FullPath())]
	if class != routeRewrite && class != routePlain {
		apierr.Message(c, http.StatusForbidden, "this route is not open to remote hosts")
		c.Abort()
		return true
	}
	st, err := h.mgr.Status(host)
	if err != nil {
		apierr.Message(c, http.StatusNotFound, "remote host not found")
		c.Abort()
		return true
	}
	if api.check != nil && !api.check(c, host, st) {
		c.Abort()
		return true
	}
	h.forward(c, host, remotePath, class, api)
	c.Abort()
	return true
}

// projectsAPI is the Projects policy: every `id` / `*_id` field is an entity
// (remotehost.PrefixIDs), threads of older hosts live at the old paths, and
// the event streams and sidebar reads are passive.
func (h *Handler) projectsAPI() *gatewayAPI {
	return &gatewayAPI{
		routes: projectsGroupRoutes(),
		prefix: func(_ *gin.Context, host string, body []byte) []byte { return remotehost.PrefixIDs(host, body) },
		// Side questions are literal strings, not entity IDs.
		keepBody: func(fullPath string) bool { return strings.HasSuffix(fullPath, "/btw") },
		check: func(c *gin.Context, host string, st remotehost.RemoteHostStatus) bool {
			// Unlike projects and threads, a scoped bookmark read also returns
			// saved side messages. Never forward a host-wide query. The source
			// verifies the thread belongs to this project on reads and writes.
			if !strings.Contains(c.FullPath(), "/bookmarks") {
				return true
			}
			ids := c.Request.URL.Query()["project"]
			_, allowed := chosen(st)[remotehost.StripHost(host, c.Query("project"))]
			if len(ids) != 1 || !allowed {
				apierr.Message(c, http.StatusForbidden, "project unavailable")
				return false
			}
			return true
		},
		passive: func(c *gin.Context, remotePath string) bool {
			return c.FullPath() == "/api/v1/projects/:id/events" || remotePath == "/api/v1/projects/events"
		},
		remotePath: func(ctx context.Context, host, p string) string { return h.remotePath(ctx, host, p) },
		created: func(c *gin.Context, host string, raw []byte) {
			if c.Request.Method == http.MethodPost && c.FullPath() == "/api/v1/projects" {
				h.chooseCreated(host, raw)
			}
		},
	}
}
