package configapply

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"

	"github.com/tingly-dev/tingly-box/internal/agent"
	"github.com/tingly-dev/tingly-box/internal/config"
)

// GetAmpConfig reads amp.url and whether its credential is present from Amp's
// local config so reopening the editor restores durable state. The credential
// itself is not returned.
func (h *Handler) GetAmpConfig(c *gin.Context) {
	applied, err := config.ReadAmpAppliedState()
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, AmpConfigResponse{
		Success: true,
		Exists:  applied.Configured,
		URL:     applied.URL,
		HasKey:  applied.HasKey,
	})
}

// ApplyAmpConfigFromState points the Amp CLI at this gateway: amp.url in
// ~/.config/amp/settings.json and the user's Amp API key in
// ~/.local/share/amp/secrets.json. Account/thread traffic is proxied back to
// Amp; model traffic is served by the amp scenario.
func (h *Handler) ApplyAmpConfigFromState(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, ApplyAmpConfigResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	result, err := agent.ApplyAmp(cfg, cfg.LocalBaseURL())
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApplyAmpConfigResponse{
			Success: false,
			Message: "Internal error: " + err.Error(),
		})
		return
	}

	message := ""
	if !result.Settings.Success && result.Settings.Message != "" {
		message = result.Settings.Message
	} else if !result.Secrets.Success {
		message = result.Secrets.Message
	}

	c.JSON(http.StatusOK, ApplyAmpConfigResponse{
		Success:        result.Settings.Success && result.Secrets.Success,
		SettingsResult: result.Settings,
		SecretsResult:  result.Secrets,
		URL:            result.URL,
		Message:        message,
	})
}

// GetAmpConfigPreview returns the JSON that ApplyAmpConfigFromState would
// write. The secrets document uses a placeholder key: the real one is the
// user's Amp API key, which stays in the secrets file and is never echoed.
func (h *Handler) GetAmpConfigPreview(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, AmpConfigPreviewResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	var req PreviewAmpConfigRequest
	// An absent body is fine; a malformed one would silently drop baseUrl.
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, AmpConfigPreviewResponse{Success: false, Message: "Invalid request body: " + err.Error()})
		return
	}
	baseURL, err := manualBaseURL(cfg, req.BaseURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, AmpConfigPreviewResponse{Success: false, Message: err.Error()})
		return
	}

	settingsJSON, err := config.RenderAmpSettingsJSON(baseURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, AmpConfigPreviewResponse{Success: false, Message: "Failed to render settings: " + err.Error()})
		return
	}
	secretsJSON, err := config.RenderAmpSecretsJSON(baseURL, "<your Amp API key from `amp login`>")
	if err != nil {
		c.JSON(http.StatusInternalServerError, AmpConfigPreviewResponse{Success: false, Message: "Failed to render secrets: " + err.Error()})
		return
	}
	ampKey, _ := config.ReadAmpApiKey()

	c.JSON(http.StatusOK, AmpConfigPreviewResponse{
		Success:      true,
		SettingsJSON: string(settingsJSON),
		SecretsJSON:  string(secretsJSON),
		URL:          baseURL,
		HasKey:       ampKey != "",
	})
}

// GetAmpConfigStatus compares amp.url and its credential with what an apply
// would write now.
func (h *Handler) GetAmpConfigStatus(c *gin.Context) {
	applied, err := config.ReadAmpAppliedState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClientConfigStatusResponse{Error: err.Error()})
		return
	}
	var expectedURL, expectedKey string
	if h.config != nil {
		expectedURL = h.config.LocalBaseURL()
		expectedKey, _ = config.ReadAmpApiKey()
	}
	state, diffs := config.CompareAmpConfig(applied, expectedURL, expectedKey)
	c.JSON(http.StatusOK, ClientConfigStatusResponse{
		Success:     true,
		State:       state,
		Path:        "~/.config/amp/settings.json",
		Differences: toDifferences(diffs),
	})
}

// RestoreAmpConfig rolls Amp's config files back to their most recent backup.
func (h *Handler) RestoreAmpConfig(c *gin.Context) {
	h.restoreAgent(c, agent.AgentTypeAmp)
}
