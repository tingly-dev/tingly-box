package toolconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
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

// writeClaudeFilesTwice leaves both Claude Code files as two applies do: the
// first content backed up, the second apply's live.
func writeClaudeFilesTwice(t *testing.T, first, second string) {
	t.Helper()
	for _, path := range []string{claudeSettingsPath(t), claudeOnboardingPath(t)} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(first), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var doc struct{ Env map[string]string }
	if err := json.Unmarshal([]byte(second), &doc); err != nil {
		t.Fatal(err)
	}
	if _, err := serverconfig.ApplyClaudeSettingsFromEnv(doc.Env); err != nil {
		t.Fatal(err)
	}
	if _, err := serverconfig.ApplyClaudeOnboarding(map[string]interface{}{"hasCompletedOnboarding": true}); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreAgent_ClaudeCode_NoBackupFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	result, err := RestoreAgent(AgentTypeClaudeCode)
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

func TestRestoreAgent_ClaudeCode_AfterTwoApplies(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	writeClaudeFilesTwice(t, `{"env":{"ANTHROPIC_AUTH_TOKEN":"key-1"}}`, `{"env":{"ANTHROPIC_AUTH_TOKEN":"key-2"}}`)

	result, err := RestoreAgent(AgentTypeClaudeCode)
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
