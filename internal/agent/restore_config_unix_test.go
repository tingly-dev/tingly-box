//go:build unix

package agent

import (
	"os"
	"testing"
	"time"
)

func TestRestoreConfigBackup_ReadOnlyConfigFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write read-only files")
	}
	realPath := setupRestoreConfigHome(t, "claude_settings")
	writeConfigFile(t, realPath, `{"env":{"A":"current"}}`)
	backup := writeFakeBackup(t, realPath, time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local), `{"env":{"A":"old"}}`)
	if err := os.Chmod(realPath, 0o444); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(realPath, 0o644) })

	if _, err := RestoreConfigBackup("claude_settings", backup); err == nil {
		t.Fatal("expected restore to fail on a read-only config")
	}
	if got := readConfigFile(t, realPath); got != `{"env":{"A":"current"}}` {
		t.Errorf("read-only config changed to %q", got)
	}
}
