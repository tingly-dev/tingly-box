package scenario

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// GET /scenario/:scenario/flags replaces the per-flag fan-out a page used to
// make; it must answer exactly what the individual endpoints would.
func TestGetScenarioFlagsMatchesIndividualReads(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)

	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioClaudeCode, constant.ExtensionGuardrails, true))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioClaudeCode, constant.ExtensionProjects, true))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioClaudeCode, constant.FlagSkipUsage, true))
	require.NoError(t, cfg.SetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagThinkingEffort, "high"))
	require.NoError(t, cfg.SetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagWebTool, "mcp_web_search,mcp_web_fetch"))
	require.NoError(t, cfg.SetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagRecordingV2, "client_request"))
	require.NoError(t, cfg.SetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagMCPProfile, "default"))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/scenario/:scenario/flags", NewHandler(cfg, &mockRemoteControlController{}).GetScenarioFlags)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/scenario/claude_code/flags", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var got ScenarioFlagsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.True(t, got.Success)
	require.Equal(t, typ.ScenarioClaudeCode, got.Data.Scenario)

	for name, want := range got.Data.Flags {
		require.Equal(t, cfg.GetScenarioFlag(typ.ScenarioClaudeCode, name), want, "flag %s", name)
	}
	for name, want := range got.Data.StringFlags {
		require.Equal(t, cfg.GetScenarioStringFlag(typ.ScenarioClaudeCode, name), want, "string flag %s", name)
	}

	require.NotContains(t, got.Data.Flags, "unified")
	require.NotContains(t, got.Data.Flags, "separate")
	// All registered keys are present, not only the ones this test set.
	for _, name := range []string{
		constant.FlagSkipUsage,
		constant.ExtensionGuardrails, constant.ExtensionSkillIDE, constant.ExtensionProjects,
	} {
		_, ok := got.Data.Flags[name]
		require.True(t, ok, "missing bool flag %s", name)
	}
	for _, name := range []string{
		constant.FlagThinkingEffort, constant.FlagRecordingV2, constant.FlagCustomUserAgent,
		constant.FlagWebTool, constant.FlagMCPProfile,
	} {
		_, ok := got.Data.StringFlags[name]
		require.True(t, ok, "missing string flag %s", name)
	}

	require.True(t, got.Data.Flags[constant.ExtensionGuardrails])
	require.True(t, got.Data.Flags[constant.ExtensionProjects])
	require.False(t, got.Data.Flags[constant.ExtensionSkillIDE])
	require.True(t, got.Data.Flags[constant.FlagSkipUsage])
	require.Equal(t, "high", got.Data.StringFlags[constant.FlagThinkingEffort])
	require.Equal(t, "default", got.Data.StringFlags[constant.FlagMCPProfile])
}

func TestScenarioRetiredModeFlags(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	h := NewHandler(cfg, &mockRemoteControlController{})
	router := gin.New()
	const path = "/scenario/:scenario/flag/:flag"
	router.GET(path, h.GetScenarioFlag)
	router.PUT(path, h.SetScenarioFlag)
	for _, name := range []string{"unified", "separate"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(method, "/scenario/claude_code/flag/"+name, strings.NewReader(`{"value":true}`)))
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		}
	}
}
