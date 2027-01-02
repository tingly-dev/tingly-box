package configapply

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	aiagent "github.com/tingly-dev/tingly-box/ai/agent"
	"github.com/tingly-dev/tingly-box/internal/agent"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
)

// ListConfigBackups lists the on-disk backups of one restorable config file
// (claude_settings, claude_onboarding or opencode), newest first.
func (h *Handler) ListConfigBackups(c *gin.Context) {
	configType := c.Param("configType")
	rc, backups, err := agent.ListConfigBackups(configType)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, agent.ErrUnknownRestoreConfigType) {
			status = http.StatusBadRequest
		}
		apierr.Failure(c, status, err.Error())
		return
	}
	c.JSON(http.StatusOK, ConfigBackupsResponse{
		Success:    true,
		ConfigType: rc.Type,
		TargetPath: rc.DisplayPath,
		Backups:    backups,
	})
}

// RestoreConfigBackup restores one restorable config file from a specific
// backup (the backupPath comes from ListConfigBackups). The current config is
// backed up first, so the restore can itself be undone from the backup list.
func (h *Handler) RestoreConfigBackup(c *gin.Context) {
	configType := c.Param("configType")
	var req RestoreBackupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Failure(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	h.restoreConfigBackup(c, configType, req.BackupPath)
}

// restoreConfigBackup is the shared body of the backup-specific restore
// handlers. It writes a RestoreBackupResponse for both outcomes.
func (h *Handler) restoreConfigBackup(c *gin.Context, configType, backupPath string) {
	if strings.TrimSpace(backupPath) == "" {
		c.JSON(http.StatusBadRequest, RestoreBackupResponse{
			Success: false,
			Message: "backupPath is required",
			Error:   "backupPath is required",
		})
		return
	}

	result, err := agent.RestoreConfigBackup(configType, backupPath)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, agent.ErrUnknownRestoreConfigType) || errors.Is(err, agent.ErrInvalidBackup) {
			status = http.StatusBadRequest
		}
		msg := err.Error()
		if result != nil && result.Message != "" {
			msg = result.Message
		}
		c.JSON(status, RestoreBackupResponse{
			Success:      false,
			RestoredPath: backupTargetDisplayPath(configType),
			Message:      msg,
			Error:        msg,
		})
		return
	}
	if configType == "claude_settings" {
		// Restoring the main settings changes what agent sessions launch with;
		// let a running one follow it (same as RestoreClaudeConfig).
		h.agentConfigChanged()
	}
	c.JSON(http.StatusOK, RestoreBackupResponse{
		Success:      true,
		RestoredPath: backupTargetDisplayPath(configType),
		RestoredFrom: result.RestoredFrom,
		BackupPath:   result.PreRestoreBackup,
		Message:      result.Message,
	})
}

// backupTargetDisplayPath returns the display path of a config type, or the
// config type itself when it is unknown.
func backupTargetDisplayPath(configType string) string {
	if rc, ok := agent.LookupRestorableConfig(configType); ok {
		return rc.DisplayPath
	}
	return configType
}

// DeleteConfigBackup deletes one backup of a restorable config file. The
// backup is selected with the `backupPath` query parameter.
func (h *Handler) DeleteConfigBackup(c *gin.Context) {
	configType := c.Param("configType")
	backupPath := c.Query("backupPath")
	if strings.TrimSpace(backupPath) == "" {
		c.JSON(http.StatusBadRequest, DeleteConfigBackupResponse{
			Success: false,
			Message: "backupPath query parameter is required",
			Error:   "backupPath query parameter is required",
		})
		return
	}
	if err := agent.DeleteConfigBackup(configType, backupPath); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, agent.ErrUnknownRestoreConfigType) || errors.Is(err, agent.ErrInvalidBackup) {
			status = http.StatusBadRequest
		}
		c.JSON(status, DeleteConfigBackupResponse{
			Success: false,
			Message: err.Error(),
			Error:   err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, DeleteConfigBackupResponse{
		Success: true,
		Message: "Deleted backup " + backupPath,
	})
}

// RestoreOpenCodeConfig rolls back OpenCode config files to their most
// recent backup. Mirrors the CLI 'agent restore opencode' flow.
//
// OpenCode is also a restorable config type of the backup API, so when the
// body names a backupPath this restores that specific backup instead.
func (h *Handler) RestoreOpenCodeConfig(c *gin.Context) {
	var req RestoreBackupRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apierr.Failure(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	if req.BackupPath != "" {
		h.restoreConfigBackup(c, "opencode", req.BackupPath)
		return
	}
	h.restoreAgent(c, aiagent.AgentTypeOpenCode)
}
