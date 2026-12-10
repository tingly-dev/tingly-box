package claude

import (
	"context"
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// Claude Code takes every optional control agentboot defines, takes a message
// mid-turn, and compacts; prompt suggestions depend on the binary.
func TestAgentSupport(t *testing.T) {
	for _, tc := range []struct {
		help    string
		suggest bool
	}{
		{"Options:\n  --prompt-suggestions  Predict the next prompt\n  --verbose", true},
		{"Options:\n  --verbose", false},
	} {
		a := NewAgentWithConfig(DefaultConfig())
		cli, _ := fakeCLI(t, tc.help)
		a.SetCLIPath(cli)
		a.driver.SetForceAvailable(true)
		s := a.Support(context.Background())
		for _, k := range []agentboot.ControlKind{
			agentboot.ControlInterrupt, agentboot.ControlStopTask, agentboot.ControlSetModel,
			agentboot.ControlSetPermissionMode, agentboot.ControlApplySettings,
			agentboot.ControlContextUsage, agentboot.ControlSideQuestion, agentboot.ControlCompact,
		} {
			if !s.Has(k) {
				t.Errorf("Claude Code support lacks %s", k)
			}
		}
		if !s.Insert {
			t.Error("Claude Code support lacks insert")
		}
		if !s.Emits(agentboot.EventCompact) {
			t.Error("Claude Code support lacks the compact event")
		}
		if got := s.Emits(agentboot.EventPromptSuggestion); got != tc.suggest {
			t.Errorf("prompt suggestions supported = %v with help %q, want %v", got, tc.help, tc.suggest)
		}
	}
}
