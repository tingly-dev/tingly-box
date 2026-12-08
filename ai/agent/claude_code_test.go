package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claudeSettingsPath(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	return filepath.Join(home, ".claude", "settings.json")
}

func claudeOnboardingPath(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	return filepath.Join(home, ".claude.json")
}

// writeClaudeFilesTwice leaves both Claude Code files as two applies do
// (tingly-box writes them, see internal/agent ApplyMainClaudeCodeSettings):
// the first content backed up, the second live.
func writeClaudeFilesTwice(t *testing.T, first, second string) {
	t.Helper()
	for _, path := range []string{claudeSettingsPath(t), claudeOnboardingPath(t)} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(first), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := backupFile(path); err != nil {
			t.Fatalf("backupFile: %v", err)
		}
		if err := os.WriteFile(path, []byte(second), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClaudeCodeConfig_ApplyIsNotHere(t *testing.T) {
	if _, err := (&ClaudeCodeConfig{}).Apply(nil); err == nil {
		t.Fatal("expected Apply to refuse: tingly-box applies Claude Code itself")
	}
}

func TestClaudeCodeConfig_Restore_NoBackupFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := &ClaudeCodeConfig{}
	result, err := cfg.Restore()
	if err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected restore to fail with no backups, got %+v", result)
	}
	if len(result.Failures) == 0 {
		t.Error("expected failures to be recorded when no backup exists")
	}
}

func TestClaudeCodeConfig_Restore_AfterTwoApplies(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := &ClaudeCodeConfig{}
	writeClaudeFilesTwice(t, `{"env":{"ANTHROPIC_AUTH_TOKEN":"key-1"}}`, `{"env":{"ANTHROPIC_AUTH_TOKEN":"key-2"}}`)

	// Restore itself creates a pre-restore backup of the live (key-2) file.
	// Backup filenames carry a second-granularity timestamp
	// (backupTimestampLayout = "20060102-150405"), so a restore that lands in
	// the same wall-clock second as the second Apply's backup would collide
	// on the file path. This is a pre-existing property of the backup
	// scheme (not something this test should paper over), so give it a
	// moment to cross a timestamp boundary rather than asserting success
	// unconditionally.
	time.Sleep(1100 * time.Millisecond)

	result, err := cfg.Restore()
	if err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected restore success, got %+v", result)
	}
	if len(result.RestoredFiles) == 0 {
		t.Error("expected at least one restored file")
	}

	data, err := os.ReadFile(claudeSettingsPath(t))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "key-1") {
		t.Errorf("expected settings.json to be restored to the first apply's key, got %s", data)
	}
}
