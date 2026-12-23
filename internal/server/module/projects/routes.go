package projects

import (
	"net/http"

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
	gateway gin.HandlerFunc
	// links signs the download links that let a plain <a href> fetch a file
	// (download_link.go).
	links *downloadSigner
	// router finds the scenario handlers the profile aliases run
	// (profiles.go); nil answers them 501.
	router Router
}

// SetGateway puts a handler in front of Projects' routes (Remote's gateway).
// Call it before the routes are registered.
func (h *Handler) SetGateway(g gin.HandlerFunc) { h.gateway = g }

// SetRouter gives the profile aliases the engine whose scenario routes they
// run. Call it before the routes are registered.
func (h *Handler) SetRouter(r Router) { h.router = r }

var _ module.Module = (*Handler)(nil)

func NewHandler(app *projectsapp.App, enabled func() bool, start func()) *Handler {
	return &Handler{app: app, enabled: enabled, start: start, links: newDownloadSigner()}
}

// RegisterRoutes gives Projects a /api/v1 group of its own, so the gate
// applies to its routes and nothing else.
func (h *Handler) RegisterRoutes(rt *module.Routes) {
	group := rt.Manager.NewGroup("api", "v1", "")
	if rt.UserAuth != nil {
		group.Router.Use(h.links.auth(rt.UserAuth))
		group.Router.Use(func(c *gin.Context) {
			c.Set(projectsapp.DirectoryAuthenticatedKey, true)
			c.Next()
		})
	}
	group.Router.Use(h.gate)
	if h.gateway != nil {
		group.Router.Use(h.gateway)
	}
	group.POST("/projects/download-links", h.createDownloadLink,
		swagger.WithTags("projects"),
		swagger.WithDescription("A short-lived link to one Projects file or folder download (a library file or archive, a thread attachment), so the browser can fetch it with a plain link and stream it to disk. The link is the given path and query plus a signature that stands in for the user token on GET or HEAD of that exact URL for one minute."),
		swagger.WithRequestModel(DownloadLinkRequest{}),
		swagger.WithResponseModel(DownloadLinkResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: 400, Message: "Not a Projects download"}),
	)
	h.registerProfileAliases(group)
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
