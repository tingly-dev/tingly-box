package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setupRestoreConfigHome points HOME at a temp dir and returns the real path
// of a restorable config file.
func setupRestoreConfigHome(t *testing.T, configType string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	rc, ok := LookupRestorableConfig(configType)
	if !ok {
		t.Fatalf("LookupRestorableConfig(%q) not found", configType)
	}
	realPath, err := rc.resolvePath()
	if err != nil {
		t.Fatalf("resolvePath: %v", err)
	}
	if !strings.HasPrefix(realPath, home) {
		t.Fatalf("resolved path %q is not under test HOME %q", realPath, home)
	}
	return realPath
}

func writeConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readConfigFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestLookupRestorableConfig(t *testing.T) {
	for _, want := range []struct {
		configType  string
		displayPath string
	}{
		{"claude_settings", "~/.claude/settings.json"},
		{"claude_onboarding", "~/.claude.json"},
		{"opencode", "~/.config/opencode/opencode.json"},
	} {
		rc, ok := LookupRestorableConfig(want.configType)
		if !ok {
			t.Fatalf("LookupRestorableConfig(%q) not found", want.configType)
		}
		if rc.DisplayPath != want.displayPath {
			t.Errorf("%s display path = %q, want %q", want.configType, rc.DisplayPath, want.displayPath)
		}
		if !rc.JSON {
			t.Errorf("%s should validate JSON backups", want.configType)
		}
	}
	if _, ok := LookupRestorableConfig("nope"); ok {
		t.Error("unknown config type should not resolve")
	}
}

func TestListConfigBackups_OrdersAndValidates(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "claude_settings")
	tsOld := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	tsNew := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)

	valid := writeFakeBackup(t, realPath, tsNew, `{"env":{"A":"1"}}`)
	invalid := writeFakeBackup(t, realPath, tsOld, `not json`)
	// Unrelated files in the backup directory are ignored.
	unrelated := filepath.Join(filepath.Dir(realPath), "backup", "other.json")
	writeConfigFile(t, unrelated, `{}`)
	garbage := filepath.Join(filepath.Dir(realPath), "backup", "settings.json.bak-nope.json")
	writeConfigFile(t, garbage, `{}`)

	rc, backups, err := ListConfigBackups("claude_settings")
	if err != nil {
		t.Fatalf("ListConfigBackups: %v", err)
	}
	if rc.Type != "claude_settings" {
		t.Errorf("rc.Type = %q", rc.Type)
	}
	if len(backups) != 2 {
		t.Fatalf("got %d backups, want 2: %+v", len(backups), backups)
	}
	if backups[0].Path != valid || !backups[0].Timestamp.Equal(tsNew) {
		t.Errorf("first backup = %+v, want %s at %v", backups[0], valid, tsNew)
	}
	if !backups[0].IsRestorable {
		t.Error("valid JSON backup should be restorable")
	}
	if backups[0].Size != int64(len(`{"env":{"A":"1"}}`)) {
		t.Errorf("size = %d, want %d", backups[0].Size, len(`{"env":{"A":"1"}}`))
	}
	if backups[1].Path != invalid || !backups[1].Timestamp.Equal(tsOld) {
		t.Errorf("second backup = %+v, want %s at %v", backups[1], invalid, tsOld)
	}
	if backups[1].IsRestorable {
		t.Error("invalid JSON backup should not be restorable")
	}
}

func TestListConfigBackups_NoBackupDirIsEmpty(t *testing.T) {
	setupRestoreConfigHome(t, "claude_onboarding")
	_, backups, err := ListConfigBackups("claude_onboarding")
	if err != nil {
		t.Fatalf("ListConfigBackups: %v", err)
	}
	if len(backups) != 0 {
		t.Errorf("got %d backups, want 0", len(backups))
	}
}

func TestListConfigBackups_UnknownType(t *testing.T) {
	_, _, err := ListConfigBackups("nope")
	if !errors.Is(err, ErrUnknownRestoreConfigType) {
		t.Fatalf("err = %v, want ErrUnknownRestoreConfigType", err)
	}
}

func TestRestoreConfigBackup_RestoresChosenBackupAndBacksUpCurrent(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "claude_settings")
	current := `{"env":{"A":"current"}}`
	old := `{"env":{"A":"old"}}`
	newer := `{"env":{"A":"newer"}}`
	writeConfigFile(t, realPath, current)

	tsOld := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	tsNew := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)
	oldBackup := writeFakeBackup(t, realPath, tsOld, old)
	writeFakeBackup(t, realPath, tsNew, newer)

	result, err := RestoreConfigBackup("claude_settings", oldBackup)
	if err != nil {
		t.Fatalf("RestoreConfigBackup: %v", err)
	}
	if !result.Success {
		t.Fatalf("result.Success = false: %+v", result)
	}
	if got := readConfigFile(t, realPath); got != old {
		t.Errorf("restored content = %q, want %q", got, old)
	}
	if result.RestoredFrom != oldBackup {
		t.Errorf("RestoredFrom = %q, want %q", result.RestoredFrom, oldBackup)
	}
	if result.PreRestoreBackup == "" {
		t.Fatal("expected a pre-restore safety backup")
	}
	if got := readConfigFile(t, result.PreRestoreBackup); got != current {
		t.Errorf("pre-restore backup content = %q, want %q", got, current)
	}
	if !isBackupOf(realPath, result.PreRestoreBackup) {
		t.Errorf("pre-restore backup %q should be listed as a backup of %q", result.PreRestoreBackup, realPath)
	}
}

func TestRestoreConfigBackup_RecreatesMissingConfig(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "opencode")
	content := `{"provider":{}}`
	backup := writeFakeBackup(t, realPath, time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local), content)

	result, err := RestoreConfigBackup("opencode", backup)
	if err != nil {
		t.Fatalf("RestoreConfigBackup: %v", err)
	}
	if !result.Success {
		t.Fatalf("result.Success = false: %+v", result)
	}
	if result.PreRestoreBackup != "" {
		t.Errorf("no pre-restore backup expected when the config did not exist, got %q", result.PreRestoreBackup)
	}
	if got := readConfigFile(t, realPath); got != content {
		t.Errorf("restored content = %q, want %q", got, content)
	}
}

func TestRestoreConfigBackup_OnboardingUsesDotClaudeJson(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "claude_onboarding")
	if filepath.Base(realPath) != ".claude.json" {
		t.Fatalf("claude_onboarding path = %q, want ~/.claude.json", realPath)
	}
	backup := writeFakeBackup(t, realPath, time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local), `{"hasCompletedOnboarding":true}`)
	if _, err := RestoreConfigBackup("claude_onboarding", backup); err != nil {
		t.Fatalf("RestoreConfigBackup: %v", err)
	}
}

func TestRestoreConfigBackup_RejectsInvalidBackups(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "claude_settings")
	current := `{"env":{"A":"current"}}`
	writeConfigFile(t, realPath, current)

	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	badJSON := writeFakeBackup(t, realPath, ts, `not json`)

	// A backup of a different config file (same timestamp/name shape).
	otherConfig := filepath.Join(filepath.Dir(realPath), ".claude.json")
	foreign := writeFakeBackup(t, otherConfig, ts, `{}`)

	// A path outside the backup directory that still looks like a backup.
	traversal := filepath.Join(filepath.Dir(realPath), "backup", "..", "settings.json.bak-20260101-100000.json")
	writeConfigFile(t, traversal, `{}`)

	missing := filepath.Join(filepath.Dir(realPath), "backup", "settings.json.bak-20250101-100000.json")

	cases := map[string]string{
		"empty path":        "",
		"original path":     realPath,
		"not a backup name": filepath.Join(filepath.Dir(realPath), "backup", "settings.json"),
		"foreign backup":    foreign,
		"traversal":         traversal,
		"missing backup":    missing,
		"invalid json":      badJSON,
	}
	for name, backupPath := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := RestoreConfigBackup("claude_settings", backupPath)
			if err == nil {
				t.Fatalf("expected error for %q, got %+v", backupPath, result)
			}
			if !errors.Is(err, ErrInvalidBackup) {
				t.Errorf("err = %v, want ErrInvalidBackup", err)
			}
			if result != nil && result.Success {
				t.Errorf("result.Success = true, want false")
			}
			if got := readConfigFile(t, realPath); got != current {
				t.Errorf("original config changed to %q", got)
			}
		})
	}
}

func TestRestoreConfigBackup_UnknownType(t *testing.T) {
	_, err := RestoreConfigBackup("nope", "/tmp/whatever.json")
	if !errors.Is(err, ErrUnknownRestoreConfigType) {
		t.Fatalf("err = %v, want ErrUnknownRestoreConfigType", err)
	}
}

func TestDeleteConfigBackup(t *testing.T) {
	realPath := setupRestoreConfigHome(t, "claude_settings")
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	backup := writeFakeBackup(t, realPath, ts, `{}`)
	keep := writeFakeBackup(t, realPath, ts.Add(time.Hour), `{}`)

	otherConfig := filepath.Join(filepath.Dir(realPath), ".claude.json")
	foreign := writeFakeBackup(t, otherConfig, ts, `{}`)

	if err := DeleteConfigBackup("claude_settings", foreign); !errors.Is(err, ErrInvalidBackup) {
		t.Errorf("deleting a foreign backup: err = %v, want ErrInvalidBackup", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("foreign backup should be untouched: %v", err)
	}

	if err := DeleteConfigBackup("claude_settings", backup); err != nil {
		t.Fatalf("DeleteConfigBackup: %v", err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Errorf("deleted backup should be gone, stat err = %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("other backup should remain: %v", err)
	}

	if err := DeleteConfigBackup("claude_settings", backup); !errors.Is(err, ErrInvalidBackup) {
		t.Errorf("deleting a missing backup: err = %v, want ErrInvalidBackup", err)
	}
	if err := DeleteConfigBackup("nope", keep); !errors.Is(err, ErrUnknownRestoreConfigType) {
		t.Errorf("deleting for unknown type: err = %v, want ErrUnknownRestoreConfigType", err)
	}
}
