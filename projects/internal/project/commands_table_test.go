package project

import (
	"testing"

	"github.com/tingly-dev/tingly-box/remote/agent"
)

// The web composer's built-ins are the shared command table's web commands
// (remote/agent): one list for IM and web, so a skill can never shadow one.
func TestBuiltInCommandsAreTheSharedTablesWebCommands(t *testing.T) {
	web := agent.WebCommandNames()
	if len(builtInCommandNames) != len(web) {
		t.Fatalf("built-ins %v, shared web commands %v", builtInCommandNames, web)
	}
	for _, name := range web {
		if !builtInCommandNames[name] {
			t.Errorf("/%s is a web command in the shared table but not a built-in here", name)
		}
		if parseCommand("/"+name).kind == notCommand {
			t.Errorf("/%s is a built-in nobody parses", name)
		}
	}
}
