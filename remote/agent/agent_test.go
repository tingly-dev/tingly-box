package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/agentboot"
)

func TestCommandsAreDescribedOnce(t *testing.T) {
	seen := map[string]bool{}
	orders := map[int]bool{}
	for _, c := range Commands() {
		assert.False(t, seen[c.Name], "duplicate %s", c.Name)
		assert.False(t, orders[c.Order], "duplicate order %d", c.Order)
		seen[c.Name], orders[c.Order] = true, true
		assert.True(t, IsCommand(c.Name), c.Name)
		assert.True(t, strings.HasPrefix(c.Usage, "/"+c.Name), "usage %q starts with its command", c.Usage)
		assert.NotEmpty(t, c.Help, c.Name)
		assert.False(t, strings.HasSuffix(c.Help, "."), "%s: no final period", c.Name)
	}
	assert.False(t, IsCommand("dir"), "folder commands are Remote's own")
}

// One table serves IM and the web composer: the web's built-ins are the
// commands marked Web, and a command that runs a control names it.
func TestCommandsSayWhereTheyRunAndWhatTheyControl(t *testing.T) {
	assert.Equal(t, []string{CommandClear, CommandCompact, CommandBtw}, WebCommandNames())
	controls := map[string]agentboot.ControlKind{}
	for _, c := range Commands() {
		controls[c.Name] = c.Control
	}
	assert.Equal(t, agentboot.ControlInterrupt, controls[CommandStop])
	assert.Equal(t, agentboot.ControlSetPermissionMode, controls[CommandYolo])
	assert.Equal(t, agentboot.ControlCompact, controls[CommandCompact])
	assert.Equal(t, agentboot.ControlSideQuestion, controls[CommandBtw])
	assert.Empty(t, controls[CommandStatus], "status reads the session; it controls nothing")
}
