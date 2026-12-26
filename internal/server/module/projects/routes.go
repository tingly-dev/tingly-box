package projects

import (
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Handler mounts Projects' routes (all under /api/v1/projects) behind user
// auth and the feature flag.
type Handler struct {
	app *projectsapp.App
	// enabled is the feature flag. While it is off every route answers 404:
	// Projects runs Claude Code on this machine, so a disabled feature must
	// be unreachable, not just hidden from the nav.
	enabled func() bool
	// start runs when a request first finds the flag on; it starts the
	// Projects runtime (once).
	start func()
	// gateway, when set, runs before Projects' own handlers: Remote's, which
	// sends a request naming a remote host's id to that host
	// (.design/remote-hosts.md D14).
	gateway func(*swagger.RouteGroup) gin.HandlerFunc
	// links signs the download links that let a plain <a href> fetch a file
	// (download_link.go).
	links *downloadSigner
}

// SetGateway puts a handler in front of Projects' routes (Remote's gateway).
// It is built for the group the routes go on, which it reads each route's
// declared remote class from. Call it before the routes are registered.
func (h *Handler) SetGateway(g func(*swagger.RouteGroup) gin.HandlerFunc) { h.gateway = g }

var _ module.Module = (*Handler)(nil)

func NewHandler(app *projectsapp.App, enabled func() bool, start func()) *Handler {
	return &Handler{app: app, enabled: enabled, start: start, links: newDownloadSigner()}
}

// RegisterRoutes gives Projects a /api/v1 group of its own, so the gate
// applies to its routes and nothing else.
func (h *Handler) RegisterRoutes(rt *module.Routes) {
	// Every route of the group declares how the remote-hosts gateway treats it
	// (x-remote, .design/remote-hosts.md D16); codegen fails on one that does not.
	group := rt.Manager.NewGroup("api", "v1", "", swagger.GroupRequireExtension(swagger.RemoteExtension))
	if rt.UserAuth != nil {
		group.Router.Use(eventAuthorization, h.links.auth(rt.UserAuth))
		group.Router.Use(func(c *gin.Context) {
			c.Set(projectsapp.DirectoryAuthenticatedKey, true)
			c.Next()
		})
	}
	group.Router.Use(h.gate)
	if h.gateway != nil {
		group.Router.Use(h.gateway(group))
	}
	group.POST("/projects/download-links", h.createDownloadLink,
		swagger.WithTags("projects"),
		swagger.WithDescription("A short-lived link to one Projects file or folder download (a library file or archive, a thread attachment), so the browser can fetch it with a plain link and stream it to disk. The link is the given path and query plus a signature that stands in for the user token on GET or HEAD of that exact URL for one minute."),
		swagger.WithRequestModel(DownloadLinkRequest{}),
		swagger.WithResponseModel(DownloadLinkResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: 400, Message: "Not a Projects download"}),
		// A signed link is good on the box that signed it only.
		swagger.WithRemoteClass(swagger.RemoteLocal),
	)
	h.app.Register(group)
}

func (h *Handler) gate(c *gin.Context) {
	if h.enabled == nil || !h.enabled() {
		apierr.Message(c, http.StatusNotFound, "projects is disabled")
		c.Abort()
		return
	}
	if h.start != nil {
		h.start()
	}
	c.Next()
}

// The browser WebSocket API cannot set Authorization. Translate its second
// protocol offer before user auth and never echo the credential on upgrade.
func eventAuthorization(c *gin.Context) {
	if c.FullPath() != "/api/v1/projects/events" || !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
		return
	}
	protocol, encoded, ok := strings.Cut(c.GetHeader("Sec-WebSocket-Protocol"), ",")
	if !ok || protocol != "projects.v1" {
		return
	}
	c.Request.Header.Set("Sec-WebSocket-Protocol", protocol)
	value, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(encoded))
	if err == nil && strings.HasPrefix(string(value), "Bearer ") && c.GetHeader("Authorization") == "" {
		c.Request.Header.Set("Authorization", string(value))
	}
}
