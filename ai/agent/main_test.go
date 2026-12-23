package agent

import (
	"os"
	"testing"
)

// TestMain keeps every test in this package away from the developer's real
// home directory, should one ever resolve a config path.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "tb-agent-test-home-")
	if err != nil {
		panic("failed to create isolated test home: " + err.Error())
	}
	defer os.RemoveAll(tmp)
	os.Setenv("HOME", tmp)
	os.Setenv("USERPROFILE", tmp)
	os.Exit(m.Run())
}
