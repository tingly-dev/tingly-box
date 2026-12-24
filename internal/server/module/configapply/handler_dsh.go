package configapply

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"

	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// GetDshConfig reads the values previously applied to the user's
// $DSH_HOME/settings.yaml so reopening the editor restores durable state.
// Routing/auth fields are not returned (see DshConfigResponse).
func (h *Handler) GetDshConfig(c *gin.Context) {
	prefs, exists, err := config.ReadDshSettings()
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	if prefs == nil {
		prefs = config.DefaultDshPrefs()
	}
	c.JSON(http.StatusOK, DshConfigResponse{
		Success:     true,
		Exists:      exists,
		Preferences: *prefs,
	})
}

// ApplyDshConfigFromState applies the DeepSeek Harness (dsh) configuration
// derived from the active dsh scenario rules. Mirrors the Codex endpoint: it
// does NOT touch routing rules — those are managed via the rules UI.
func (h *Handler) ApplyDshConfigFromState(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, ApplyDshConfigResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	// preferences is optional; an absent/empty body falls back to defaults.
	var req ApplyDshConfigRequest
	_ = c.ShouldBindJSON(&req)

	// The same apply as the CLI's `agent apply dsh`.
	result, err := toolconfig.ApplyDsh(cfg, cfg.LocalBaseURL(), req.Preferences)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApplyDshConfigResponse{
			Success: false,
			Message: "Internal error: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, ApplyDshConfigResponse{
		Success:           result.Settings.Success && result.Credentials.Success,
		SettingsResult:    result.Settings,
		CredentialsResult: result.Credentials,
		Models:            result.Models,
	})
}

// GetDshConfigPreview returns the YAML that ApplyDshConfigFromState would
// write to fresh files. The real apply still merges into any existing
// $DSH_HOME/settings.yaml / .credentials.yaml; this preview just shows the
// managed slice.
func (h *Handler) GetDshConfigPreview(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, DshConfigPreviewResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	var req PreviewDshConfigRequest
	// An absent body is fine; a malformed one would silently drop baseUrl.
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, DshConfigPreviewResponse{Success: false, Message: "Invalid request body: " + err.Error()})
		return
	}
	baseURL, err := manualBaseURL(cfg, req.BaseURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, DshConfigPreviewResponse{Success: false, Message: err.Error()})
		return
	}
	prefs := req.Preferences
	if prefs == nil {
		prefs = config.DefaultDshPrefs()
	}

	models := toolconfig.ScenarioRuleModels(cfg, typ.ScenarioDsh)

	dshBaseURL := baseURL + "/tingly/dsh"
	apiKey := h.config.GetModelToken()

	settingsYaml, err := config.RenderDshSettingsYAML(dshBaseURL, models, prefs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, DshConfigPreviewResponse{
			Success: false,
			Message: "Failed to render settings: " + err.Error(),
		})
		return
	}

	credentialsYamlBytes, err := config.RenderDshCredentialsYAML(apiKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, DshConfigPreviewResponse{
			Success: false,
			Message: "Failed to render credentials: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, DshConfigPreviewResponse{
		Success:         true,
		SettingsYaml:    string(settingsYaml),
		CredentialsYaml: string(credentialsYamlBytes),
		Models:          models,
	})
}

// RestoreDshConfig rolls back dsh config files to their most recent backup.
func (h *Handler) RestoreDshConfig(c *gin.Context) {
	h.restoreAgent(c, toolconfig.AgentTypeDsh)
}
