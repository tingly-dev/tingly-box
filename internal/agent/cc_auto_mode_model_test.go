package agent

import (
	"testing"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func newTestConfig(t *testing.T) *serverconfig.Config {
	t.Helper()
	cfg, err := serverconfig.NewConfig(serverconfig.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAutoModeModel_EmptyClassifierFollowsDefault(t *testing.T) {
	cfg := newTestConfig(t)
	models, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	if got := models[EnvClaudeCodeAutoModeModel]; got != "cc" {
		t.Fatalf("classifier must request the default route %q, got %q", "cc", got)
	}
	// Even a pre-existing config that has no classifier rule at all.
	cfg2 := &serverconfig.Config{}
	models, _ = ClaudeCodeSlotModels(cfg2, string(typ.ScenarioClaudeCode), false)
	if got := models[EnvClaudeCodeAutoModeModel]; got != "cc" {
		t.Fatalf("missing rule: want cc, got %q", got)
	}
}

func TestAutoModeModel_ConfiguredClassifierIsUsed(t *testing.T) {
	cfg := newTestConfig(t)
	if _, err := cfg.SetClaudeCodeSlot(typ.ScenarioClaudeCode, "classifier", true); err != nil {
		t.Fatal(err)
	}
	models, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	if got := models[EnvClaudeCodeAutoModeModel]; got != "classifier" {
		t.Fatalf("active classifier rule must be requested, got %q", got)
	}
}

func TestAutoModeModel_InjectedByDefault(t *testing.T) {
	env, err := DefaultClaudeCodePrefs().ToEnv("http://localhost:12580", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if env[EnvClaudeCodeAutoModeModel] != "cc" {
		t.Fatalf("default env missing %s=cc: %v", EnvClaudeCodeAutoModeModel, env)
	}
}
