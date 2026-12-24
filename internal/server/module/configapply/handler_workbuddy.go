package configapply

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
)

// ApplyWorkBuddyConfigFromState writes the active WorkBuddy-scenario rules into
// the models.json of every installed WorkBuddy edition. Like the other agents it
// does NOT touch routing rules, and unlike OpenCode it does not invent a default
// model: with no rules there is nothing to write, which is reported instead of
// creating a phantom entry.
func (h *Handler) ApplyWorkBuddyConfigFromState(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, ApplyWorkBuddyConfigResponse{
			WorkBuddyApplyResult: toolconfig.WorkBuddyApplyResult{ApplyResult: toolconfig.ApplyResult{Message: "Global config not available"}},
		})
		return
	}
	result, err := toolconfig.ApplyWorkBuddy(cfg)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApplyWorkBuddyConfigResponse{
			WorkBuddyApplyResult: toolconfig.WorkBuddyApplyResult{ApplyResult: toolconfig.ApplyResult{Message: "Internal error: " + err.Error()}},
		})
		return
	}
	c.JSON(http.StatusOK, ApplyWorkBuddyConfigResponse{WorkBuddyApplyResult: *result})
}

// GetWorkBuddyConfigPreview returns the models.json entries Auto Config would
// write now, with the API key masked.
func (h *Handler) GetWorkBuddyConfigPreview(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, WorkBuddyConfigPreviewResponse{Message: "Global config not available"})
		return
	}
	preview, err := toolconfig.PreviewWorkBuddy(cfg)
	if err != nil {
		c.JSON(http.StatusInternalServerError, WorkBuddyConfigPreviewResponse{Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, WorkBuddyConfigPreviewResponse{Success: true, ConfigJSON: preview.ConfigJSON, Path: preview.Path, Models: preview.Models, Message: preview.Message})
}

func (h *Handler) GetWorkBuddyConfigStatus(c *gin.Context) {
	path, state, diffs, err := toolconfig.WorkBuddyStatus(h.config)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClientConfigStatusResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, ClientConfigStatusResponse{Success: true, State: state, Path: path, Differences: toDifferences(diffs)})
}

func (h *Handler) RestoreWorkBuddyConfig(c *gin.Context) {
	result, err := toolconfig.RestoreWorkBuddy()
	if err != nil {
		c.JSON(http.StatusInternalServerError, RestoreConfigResponse{AgentType: "workbuddy", Message: "Restore failed: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, restoreResponse(result))
}
