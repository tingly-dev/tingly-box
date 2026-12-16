// Package remotehosts mounts the Remote host API (/api/v1/remote-hosts)
// behind user auth and the remote_hosts flag.
package remotehosts

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Handler serves the Remote host API.
type Handler struct {
	cfg     *config.Config
	mgr     *remotehost.Manager
	enabled func() bool
	// legacy remembers which hosts serve threads at the old paths.
	legacy legacyHosts
}

// NewHandler builds the handler. mgr is nil during schema generation; enabled
// is then false, so no handler runs.
func NewHandler(cfg *config.Config, mgr *remotehost.Manager, enabled func() bool) *Handler {
	return &Handler{cfg: cfg, mgr: mgr, enabled: enabled}
}

// HostListResponse is every configured host with its status.
type HostListResponse struct {
	Hosts []remotehost.RemoteHostStatus `json:"hosts"`
}

// StatusResponse is one host's status.
type RemoteHostStatusResponse struct {
	Host remotehost.RemoteHostStatus `json:"host"`
}

// HostRequest is the create/update body. Secrets are write-only: an empty
// value on update keeps the stored one.
type HostRequest struct {
	Name          string              `json:"name"`
	Enabled       *bool               `json:"enabled"`
	SSH           remotehost.SSHAuth  `json:"ssh"`
	Remote        remotehost.Endpoint `json:"remote"`
	Token         string              `json:"token"`
	KeyPassphrase string              `json:"key_passphrase"`
	Password      string              `json:"password"`
}

// TestHostRequest tests a host that has not been saved yet.
type TestHostRequest struct {
	SSH                remotehost.SSHAuth  `json:"ssh"`
	Remote             remotehost.Endpoint `json:"remote"`
	Token              string              `json:"token"`
	KeyPassphrase      string              `json:"key_passphrase"`
	Password           string              `json:"password"`
	TrustedFingerprint string              `json:"trusted_fingerprint"`
}

// TrustRequest is the fingerprint the user confirmed.
type TrustRequest struct {
	Fingerprint string `json:"fingerprint" binding:"required"`
}

// ProjectsRequest is the local subscription list for one host: which remote
// projects appear in this Workspace. It is not a write to the remote.
type ProjectsRequest struct {
	Projects []remotehost.ProjectRef `json:"projects"`
}

// OKResponse is an empty success.
type RemoteHostsOKResponse struct {
	Success bool `json:"success"`
}

// proxiedPath is what the proxy forwards: the remote's Projects API, the
// routes the Projects pages call, and nothing else of that tingly-box (its
// providers, rules, tokens, config). Ids are opaque path segments.
var proxiedPath = regexp.MustCompile(`^/api/v1/projects(/[A-Za-z0-9._~-]+)*$`)

// notProxied are Projects routes that belong to this box, not the remote's:
// IM bindings name this box's bots (.design/remote-hosts.md D13).
var notProxied = regexp.MustCompile(`^/api/v1/projects/channel-bindings(/|$)`)

// AllowedPath reports whether the proxy may forward this path, the remote's
// own `/api/v1/…` path. It is the whole barrier: everything else is refused.
func AllowedPath(p string) bool {
	if p != path.Clean(p) || !proxiedPath.MatchString(p) || notProxied.MatchString(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

var _ module.Module = (*Handler)(nil)

// RegisterRoutes mounts the API behind user auth and the feature flag.
func (h *Handler) RegisterRoutes(rt *module.Routes) {
	group := rt.Manager.NewGroup("api", "v1", "")
	if rt.UserAuth != nil {
		group.Router.Use(rt.UserAuth)
	}
	group.Router.Use(h.gate)

	group.GET("/remote-hosts", h.list,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("List every configured remote host with its connection state; never returns secrets"),
		swagger.WithResponseModel(HostListResponse{}))
	group.POST("/remote-hosts", h.create,
		swagger.WithTags("remote-hosts"),
		swagger.WithRequestModel(HostRequest{}),
		swagger.WithDescription("Add a remote host and start connecting"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.POST("/remote-hosts/test", h.testNew,
		swagger.WithTags("remote-hosts"),
		swagger.WithRequestModel(TestHostRequest{}),
		swagger.WithDescription("Check a host that is not saved yet: host key fingerprint, then (when trusted) SSH auth, health and Projects"),
		swagger.WithResponseModel(remotehost.RemoteHostTestResult{}))
	group.PATCH("/remote-hosts/:id", h.update,
		swagger.WithTags("remote-hosts"),
		swagger.WithRequestModel(HostRequest{}),
		swagger.WithDescription("Update a remote host and reconnect; empty secret fields keep the stored values"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.DELETE("/remote-hosts/:id", h.remove,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Remove a remote host and its secret"),
		swagger.WithResponseModel(RemoteHostsOKResponse{}))
	group.POST("/remote-hosts/:id/test", h.testExisting,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Check a saved host: host key fingerprint and, when trusted, SSH auth, health and Projects"),
		swagger.WithResponseModel(remotehost.RemoteHostTestResult{}))
	group.POST("/remote-hosts/:id/trust", h.trust,
		swagger.WithTags("remote-hosts"),
		swagger.WithRequestModel(TrustRequest{}),
		swagger.WithDescription("Pin the host key fingerprint the user confirmed and connect"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.POST("/remote-hosts/:id/connect", h.connect,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Connect now"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.POST("/remote-hosts/:id/disconnect", h.disconnect,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Disconnect and stop reconnecting"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.GET("/remote-hosts/ssh-config", h.sshConfig,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Choose from the local OpenSSH client config: the concrete Host aliases with their resolved host, user, port and jump host"),
		swagger.WithResponseModel(remotehost.SSHConfigList{}))
	group.GET("/remote-hosts/events", h.events,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("Server-sent events: host connection state changes"),
		swagger.WithResponseModel(remotehost.RemoteHostStatus{}))
	group.PUT("/remote-hosts/:id/projects", h.setProjects,
		swagger.WithTags("remote-hosts"),
		swagger.WithRequestModel(ProjectsRequest{}),
		swagger.WithDescription("Choose which of a host's remote projects appear in this Workspace (a local subscription list; the remote is not written)"),
		swagger.WithResponseModel(RemoteHostStatusResponse{}))
	group.GET("/remote-hosts/:id/proxy/*path", h.proxy,
		swagger.WithTags("remote-hosts"),
		swagger.WithDescription("One host's Projects API, as its own Projects pages call it: `path` is the remote's `/api/v1/projects…` or `/api/v1/threads…` path, with GET, POST, PUT, PATCH and DELETE. Anything else of the remote is refused."))
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		group.Router.Handle(method, "/remote-hosts/:id/proxy/*path", h.proxy)
	}
}

func (h *Handler) gate(c *gin.Context) {
	if h.enabled == nil || !h.enabled() || h.mgr == nil {
		apierr.Message(c, http.StatusNotFound, "remote hosts is disabled")
		c.Abort()
		return
	}
	h.mgr.StartEnabled()
	c.Next()
}

func (h *Handler) list(c *gin.Context) {
	c.JSON(http.StatusOK, HostListResponse{Hosts: h.mgr.List()})
}

func (h *Handler) create(c *gin.Context) {
	var req HostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	cfg := req.hostConfig("", nil)
	if req.Token == "" {
		apierr.Message(c, http.StatusBadRequest, "remote user token is required")
		return
	}
	if err := cfg.Validate(); err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		return
	}
	status, err := h.mgr.Add(cfg, remotehost.Secret{
		Token: req.Token, KeyPassphrase: req.KeyPassphrase, Password: req.Password,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	if err := h.persist(); err != nil {
		apierr.Message(c, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

func (h *Handler) update(c *gin.Context) {
	var req HostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	id := c.Param("id")
	current, err := h.mgr.Status(id)
	if err != nil {
		h.fail(c, err)
		return
	}
	cfg := req.hostConfig(id, &current)
	if req.Enabled == nil {
		cfg.Enabled = current.Enabled
	}
	if err := cfg.Validate(); err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		return
	}
	sec := h.mgr.Secret(id)
	if req.Token != "" {
		sec.Token = req.Token
	}
	if req.KeyPassphrase != "" {
		sec.KeyPassphrase = req.KeyPassphrase
	}
	if req.Password != "" {
		sec.Password = req.Password
	}
	status, err := h.mgr.Update(cfg, sec)
	if err != nil {
		h.fail(c, err)
		return
	}
	if err := h.persist(); err != nil {
		apierr.Message(c, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

func (h *Handler) remove(c *gin.Context) {
	if err := h.mgr.Remove(c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	if err := h.persist(); err != nil {
		apierr.Message(c, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, RemoteHostsOKResponse{Success: true})
}

func (h *Handler) testNew(c *gin.Context) {
	var req TestHostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	cfg := remotehost.HostConfig{SSH: req.SSH, Remote: req.Remote, Enabled: true}
	cfg.Normalize()
	res, err := h.mgr.Test(c.Request.Context(), cfg, remotehost.Secret{
		Token: req.Token, KeyPassphrase: req.KeyPassphrase, Password: req.Password,
		TrustedFingerprint: req.TrustedFingerprint,
	})
	if err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handler) testExisting(c *gin.Context) {
	id := c.Param("id")
	cfg, err := h.mgr.HostConfig(id)
	if err != nil {
		h.fail(c, err)
		return
	}
	res, err := h.mgr.Test(c.Request.Context(), cfg, h.mgr.Secret(id))
	if err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handler) trust(c *gin.Context) {
	var req TrustRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	status, err := h.mgr.Trust(c.Param("id"), req.Fingerprint)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

func (h *Handler) connect(c *gin.Context) {
	status, err := h.mgr.Connect(c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

func (h *Handler) disconnect(c *gin.Context) {
	status, err := h.mgr.Disconnect(c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

func (h *Handler) setProjects(c *gin.Context) {
	var req ProjectsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if len(req.Projects) > remotehost.MaxProjectRefs {
		apierr.Message(c, http.StatusBadRequest, "too many projects")
		return
	}
	status, err := h.mgr.SetProjects(c.Param("id"), req.Projects)
	if err != nil {
		h.fail(c, err)
		return
	}
	if err := h.persist(); err != nil {
		apierr.Message(c, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, RemoteHostStatusResponse{Host: status})
}

// sshConfig lists the local ~/.ssh/config aliases (an optional ?file= reads
// another path). Hosts are added by alias and resolved at connect time.
func (h *Handler) sshConfig(c *gin.Context) {
	list, err := remotehost.ListSSHConfig(c.Query("file"))
	if err != nil {
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *Handler) events(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	ch, leave := h.mgr.Subscribe()
	defer leave()
	for _, st := range h.mgr.List() {
		writeEvent(c, st)
	}
	c.Writer.Flush()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case st := <-ch:
			writeEvent(c, st)
		}
	}
}

func writeEvent(c *gin.Context, st remotehost.RemoteHostStatus) {
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	fmt.Fprintf(c.Writer, "data: %s\n\n", data)
	c.Writer.Flush()
}

func (h *Handler) proxy(c *gin.Context) {
	path := c.Param("path")
	if !AllowedPath(path) {
		apierr.Message(c, http.StatusNotFound, "not proxied")
		return
	}
	path = h.remotePath(c.Request.Context(), c.Param("id"), path)
	if err := h.mgr.Proxy(c.Writer, c.Request, c.Param("id"), path); err != nil {
		if c.Writer.Written() {
			return
		}
		h.fail(c, err)
	}
}

func (h *Handler) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, remotehost.ErrNotFound):
		apierr.Message(c, http.StatusNotFound, err.Error())
	case errors.Is(err, remotehost.ErrDuplicate):
		apierr.Message(c, http.StatusConflict, err.Error())
	case errors.Is(err, remotehost.ErrNotOnline):
		apierr.Message(c, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, remotehost.ErrBodyTooLarge):
		apierr.Message(c, http.StatusRequestEntityTooLarge, err.Error())
	default:
		apierr.Message(c, http.StatusBadGateway, err.Error())
	}
}

func (h *Handler) persist() error {
	if h.cfg == nil {
		return nil
	}
	return h.cfg.SetRemoteHosts(h.mgr.Configs())
}

// hostConfig builds the stored config from a request body. An update keeps the
// subscription list, which this body does not carry.
func (r HostRequest) hostConfig(id string, current *remotehost.RemoteHostStatus) remotehost.HostConfig {
	enabled := true
	if r.Enabled != nil {
		enabled = *r.Enabled
	}
	cfg := remotehost.HostConfig{
		ID: id, Name: r.Name, Enabled: enabled,
		SSH: r.SSH, Remote: r.Remote,
	}
	if current != nil {
		cfg.Projects = current.Projects
	}
	cfg.Normalize()
	return cfg
}
