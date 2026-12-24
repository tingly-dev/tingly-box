package configapply

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ClientConfigDifference preserves the HTTP schema name.
type ClientConfigDifference toolconfig.ClientConfigDiff

// ClientConfigStatusResponse reports how a tool's on-disk config relates to
// the gateway's current state.
type ClientConfigStatusResponse struct {
	Success     bool                     `json:"success"`
	State       string                   `json:"state" example:"outdated"`
	Path        string                   `json:"path,omitempty" example:"~/.claude/settings.json"`
	Differences []ClientConfigDifference `json:"differences"`
	Error       string                   `json:"error,omitempty"`
}

// GetClaudeConfigStatus compares ~/.claude/settings.json with what Auto
// Config would write for the current rules (toolconfig.BuildMainClaudeCodeEnv).
func (h *Handler) GetClaudeConfigStatus(c *gin.Context) {
	state, diffs, err := toolconfig.ClaudeConfigStatus(h.config)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClientConfigStatusResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, ClientConfigStatusResponse{
		Success:     true,
		State:       state,
		Path:        "~/.claude/settings.json",
		Differences: toDifferences(diffs),
	})
}

func toDifferences(diffs []toolconfig.ClientConfigDiff) []ClientConfigDifference {
	out := make([]ClientConfigDifference, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, ClientConfigDifference(d))
	}
	return out
}

// GetCodexConfigStatus compares ~/.codex (config.toml + the tingly model
// catalog) with the models and context windows the Codex rules produce now.
func (h *Handler) GetCodexConfigStatus(c *gin.Context) {
	applied, err := toolconfig.ReadCodexAppliedState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClientConfigStatusResponse{Error: err.Error()})
		return
	}
	state, diffs := toolconfig.CompareCodexConfig(applied, toolconfig.ScenarioRuleModels(h.config, typ.ScenarioCodex), toolconfig.BuildContextWindowsFromRules(h.config))
	c.JSON(http.StatusOK, ClientConfigStatusResponse{
		Success:     true,
		State:       state,
		Path:        "~/.codex/config.toml",
		Differences: toDifferences(diffs),
	})
}

// GetDshConfigStatus compares $DSH_HOME/settings.yaml with the models the dsh
// rules produce now.
func (h *Handler) GetDshConfigStatus(c *gin.Context) {
	applied, err := toolconfig.ReadDshAppliedState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClientConfigStatusResponse{Error: err.Error()})
		return
	}
	state, diffs := toolconfig.CompareDshConfig(applied, toolconfig.ScenarioRuleModels(h.config, typ.ScenarioDsh))
	c.JSON(http.StatusOK, ClientConfigStatusResponse{
		Success:     true,
		State:       state,
		Path:        "~/.dsh/settings.yaml",
		Differences: toDifferences(diffs),
	})
}
