package tui

import (
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"testing"
)

func (m *tuiHarnessManager) RuntimeBaseURL() string { return "http://127.0.0.1:31847" }

func TestAgentApplyUsesRunningServerAddress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mgr := newTUIHarness(t)
	t.Cleanup(func() { _ = mgr.GetGlobalConfig().CloseStores() })
	result, err := agentUseCase(mgr).Apply(&toolconfig.ApplyAgentRequest{AgentType: toolconfig.AgentTypeClaudeCode})
	require.NoError(t, err)
	require.True(t, result.Success, result.Message)
	settings, err := toolconfig.ReadMainClaudeCodeSettings()
	require.NoError(t, err)
	require.Equal(t, mgr.RuntimeBaseURL()+"/tingly/claude_code", settings.Env["ANTHROPIC_BASE_URL"])
}
