package toolconfig

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
)

// Apply reports the same targets restore uses, excluding generated artifacts.
func TestApplyRestoreTargets(t *testing.T) {
	for _, info := range ListAgentInfo() {
		t.Run(string(info.Type), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("DSH_HOME", filepath.Join(home, "dsh"))
			cfg, err := config.NewConfig(config.WithConfigDir(filepath.Join(home, "box")))
			require.NoError(t, err)
			t.Cleanup(func() { _ = cfg.CloseStores() })
			result, err := NewAgentApply(cfg, cfg.LocalBaseURL()).ApplyAgent(&ApplyAgentRequest{AgentType: info.Type})
			require.NoError(t, err)
			require.True(t, result.Success, result.Message)
			require.Equal(t, info.ConfigFiles, result.ConfigFiles)
			for _, target := range info.ConfigFiles {
				path, err := config.ExpandConfigPath(target)
				require.NoError(t, err)
				require.FileExists(t, path)
			}
		})
	}
}
