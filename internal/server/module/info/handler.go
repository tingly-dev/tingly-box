// Package versioncheck exposes the /info/* HTTP endpoints (health, config,
// version, and latest-version check). Version lookup itself is delegated to
// Checker; this file only handles request/response wiring.
package info

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/constant"
)

// Options carries the per-process metadata the /info/* handlers report.
type Options struct {
	Version      string
	ConfigFile   string
	ConfigDir    string
	LaunchSource string
	// InstanceToken, when non-empty, is echoed on the health endpoint so a
	// launcher can tell this instance from an older one still answering on
	// the same port (see server.WithInstanceToken).
	InstanceToken string
}

// Handler carries the minimal server state needed to serve /info/* endpoints.
type Handler struct {
	opts Options
	// checker keeps its 2 h cache (and its registry calls) shared across
	// requests. Building one per request made every page load do a fresh
	// registry round trip (up to 2x10 s when offline).
	checker *Checker
}

// NewHandler creates a Handler. LaunchSource is how this process was itself
// invoked (see server.WithLaunchSource) — known once at boot, never detected
// or persisted. InstanceToken is the readiness handshake described on Options.
func NewHandler(opts Options) *Handler {
	return &Handler{opts: opts, checker: New()}
}

// --- handlers ---------------------------------------------------------------

// GetHealthInfo is a lightweight health check that can be called frequently.
// It also carries the instance handshake headers: the launcher that started
// this process requires its token back before it will announce the URL.
func (h *Handler) GetHealthInfo(c *gin.Context) {
	c.Header(constant.HealthServiceHeader, constant.HealthServiceName)
	if h.opts.InstanceToken != "" {
		c.Header(constant.HealthInstanceHeader, h.opts.InstanceToken)
	}
	c.JSON(http.StatusOK, HealthInfoResponse{
		Health:  true,
		Status:  "healthy",
		Service: constant.HealthServiceName,
	})
}

// GetInfoConfig returns the runtime configuration paths.
func (h *Handler) GetInfoConfig(c *gin.Context) {
	c.JSON(http.StatusOK, ConfigInfoResponse{
		Success: true,
		Data: ConfigInfo{
			ConfigPath: h.opts.ConfigFile,
			ConfigDir:  h.opts.ConfigDir,
		},
	})
}

// GetInfoVersion returns the current running version.
func (h *Handler) GetInfoVersion(c *gin.Context) {
	c.JSON(http.StatusOK, VersionInfoResponse{
		Success: true,
		Data:    VersionInfo{Version: h.opts.Version, LaunchSource: h.opts.LaunchSource},
	})
}

// GetLatestVersion checks the npm registry for the latest published version
// and compares it with the running version.
func (h *Handler) GetLatestVersion(c *gin.Context) {
	latestVersion, releaseURL, err := h.checker.CheckLatestVersion()
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, LatestVersionResponse{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	current := h.opts.Version
	hasUpdate := CompareVersions(latestVersion, current) > 0

	c.JSON(http.StatusOK, LatestVersionResponse{
		Success: true,
		Data: LatestVersionInfo{
			CurrentVersion: current,
			LatestVersion:  latestVersion,
			HasUpdate:      hasUpdate,
			ReleaseURL:     releaseURL,
			ShouldNotify:   hasUpdate,
			LaunchSource:   h.opts.LaunchSource,
		},
	})
}
