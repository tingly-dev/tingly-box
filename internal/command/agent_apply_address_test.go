package command

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/tingly-dev/tingly-box/internal/lock"
)

// `tingly-box agent apply` runs in its own process: it must point the client
// at the server that is actually running (its runtime port and listen host),
// not the configured default port.
func TestAgentApply_UsesTheRunningServersAddress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	am := newTestAppManager(t)

	// A server holding the lock and listening on 127.0.0.1:23999.
	running := lock.NewFileLock(am.ConfigDir())
	if err := running.TryLock(); err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = running.Unlock() })
	if err := running.WritePort(23999); err != nil {
		t.Fatalf("WritePort: %v", err)
	}
	if err := running.WriteHost("127.0.0.1"); err != nil {
		t.Fatalf("WriteHost: %v", err)
	}

	captureStdout(t, func() {
		if err := (&AgentApplyFlagCmdKong{AgentType: "codex", Yes: true}).Run(am); err != nil {
			t.Fatalf("Run: %v", err)
		}
	})

	raw, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	var doc struct {
		ModelProviders map[string]struct {
			BaseURL string `toml:"base_url"`
		} `toml:"model_providers"`
	}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse config.toml: %v", err)
	}
	if got, want := doc.ModelProviders["tingly-box"].BaseURL, "http://127.0.0.1:23999/tingly/codex"; got != want {
		t.Errorf("base_url = %q, want %q", got, want)
	}
}
