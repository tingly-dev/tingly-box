package claude

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
)

func prepare(t *testing.T, opts agentboot.ExecutionOptions) (args, env []string) {
	t.Helper()
	d := NewDriver(Config{})
	d.SetCLIPath("/bin/true")
	d.SetForceAvailable(true)
	spec, err := d.Prepare(context.Background(), "", opts)
	require.NoError(t, err)
	return spec.Command[1:], spec.Env
}

func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Neutral tool limits become Claude Code's own flags, in the caller's order,
// after any agent-native names the caller gave.
func TestPrepare_ToolGroupsAndHostTools(t *testing.T) {
	args, env := prepare(t, agentboot.ExecutionOptions{
		DisallowedTools:  []string{"Foo"},
		ToolsOff:         []agentboot.ToolGroup{agentboot.ToolShell, agentboot.ToolFiles, agentboot.ToolCrossSession, agentboot.ToolScheduling},
		HostToolsAllowed: []string{"tingly-projects"},
		EagerHostTools:   true,
	})
	assert.Equal(t, "Foo,Bash,Write,Edit,SendMessage,ListAgents,CronCreate,CronDelete,CronList,ScheduleWakeup,RemoteTrigger", flagValue(args, "--disallowedTools"))
	assert.Equal(t, "mcp__tingly-projects", flagValue(args, "--allowedTools"))
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "ENABLE_TOOL_SEARCH=") {
			last = kv
		}
	}
	assert.Equal(t, "ENABLE_TOOL_SEARCH=false", last, "host tools load with the first request")

	args, env = prepare(t, agentboot.ExecutionOptions{})
	assert.Empty(t, flagValue(args, "--disallowedTools"))
	for _, kv := range env {
		assert.NotEqual(t, "ENABLE_TOOL_SEARCH=false", kv)
	}
}
