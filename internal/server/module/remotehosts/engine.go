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
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// routeClass is what the gateway does with a route for a remote host. Each
// route declares it where it is registered (swagger.WithRemoteClass, the
// spec's x-remote; .design/remote-hosts.md D16).
type routeClass int

const (
	// routeRewrite: forwarded, ids stripped on the way and prefixed on the answer.
	routeRewrite routeClass = iota + 1
	// routePlain: forwarded; the answer carries no entity ids and passes as is.
	routePlain
	// routeLocal: this box's only (IM bindings, Chats, settings); never forwarded.
	routeLocal
)

// classOf reads an x-remote value.
func classOf(v any) (routeClass, bool) {
	switch v {
	case string(swagger.RemoteRewrite):
		return routeRewrite, true
	case string(swagger.RemotePlain):
		return routePlain, true
	case string(swagger.RemoteLocal):
		return routeLocal, true
	}
	return 0, false
}

// routeClasses reads the class every route of the group declares, keyed
// "METHOD /gin/full/:path" as a request matches it. A route without one (or
// with a value this build does not know) is absent, so it stays on this box.
func routeClasses(g *swagger.RouteGroup) map[string]routeClass {
	out := map[string]routeClass{}
	for key, v := range g.RouteExtensions(swagger.RemoteExtension) {
		if c, ok := classOf(v); ok {
			out[key] = c
		}
	}
	return out
}

// gatewayAPI is one API the gateway fronts.
type gatewayAPI struct {
	// group is the route group the gateway sits on; its routes' declared
	// classes are read once, on the first request, when every route of the
	// group has been registered (the middleware is installed before them).
	group   *swagger.RouteGroup
	once    sync.Once
	classes map[string]routeClass
	// prefix puts the host on the entity ids of a JSON answer.
	prefix func(c *gin.Context, host string, body []byte) []byte
	// keepBody: the route's JSON body is literal text, never stripped.
	keepBody func(fullPath string) bool
	// checkBody refuses a stripped JSON body (it has answered); nil accepts all.
	checkBody func(c *gin.Context, host string, body []byte) bool
	// check refuses a request before it goes out (it has answered).
	check func(c *gin.Context, host string, st remotehost.RemoteHostStatus) bool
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
	class := api.class(c.Request.Method + " " + c.FullPath())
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

// class is the declared class of a route ("METHOD /gin/full/:path"); 0 when
// it declares none.
func (api *gatewayAPI) class(route string) routeClass {
	api.once.Do(func() {
		if api.group != nil {
			api.classes = routeClasses(api.group)
		}
	})
	return api.classes[route]
}

// projectsAPI is the Projects policy: every `id` / `*_id` field is an entity
// (remotehost.PrefixIDs), threads of older hosts live at the old paths, and
// the event streams and sidebar reads are passive.
func (h *Handler) projectsAPI(group *swagger.RouteGroup) *gatewayAPI {
	return &gatewayAPI{
		group:  group,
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
		remotePath: func(ctx context.Context, host, p string) string { return h.remotePath(ctx, host, p) },
		created: func(c *gin.Context, host string, raw []byte) {
			if c.Request.Method == http.MethodPost && c.FullPath() == "/api/v1/projects" {
				h.chooseCreated(host, raw)
			}
		},
	}
}
