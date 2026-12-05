package projects

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/tingly-dev/tingly-box/internal/agent"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
)

// Folder sessions run through Tingly Box's Claude Code
// profiles, pick a model tier, and hand off to `tingly-box cc --resume`.
// Projects sees a profile only as a name; these are the Tingly Box halves of
// its optional Launcher and Handoffer.

var (
	_ projectsapp.Launcher    = (*Host)(nil)
	_ projectsapp.Handoffer   = (*Host)(nil)
	_ projectsapp.MCPLauncher = (*Host)(nil)
)

// LaunchEnv routes a session's turn like @cc does, through the shared agent
// config resolver: the connection default's env, or a profile's settings file,
// which carries its own routing and so replaces the env rather than adding to
// it.
func (h *Host) LaunchEnv(ctx context.Context, profile string) ([]string, string, error) {
	if profile == "" {
		resolved, err := agent.ResolveAgentConfig(h.cfg, agent.AgentConfigRequest{
			Preset:       agent.AgentConfigProjectDefault,
			ScenarioPath: string(typ.ScenarioClaudeCode),
			BaseURL:      h.baseURL(),
			APIKey:       h.cfg.GetModelToken(),
		})
		if err != nil {
			return nil, "", err
		}
		return resolved.EnvList(), "", nil
	}
	meta, ok := h.cfg.GetProfile(typ.ScenarioClaudeCode, profile)
	if !ok {
		return nil, "", fmt.Errorf("Claude Code profile %q not found", profile)
	}
	scenarioPath := string(typ.ProfiledScenarioName(typ.ScenarioClaudeCode, meta.ID))
	_, path, err := agent.MaterializeAgentConfig(h.cfg, agent.AgentConfigRequest{
		Preset:       agent.AgentConfigProfile,
		ScenarioPath: scenarioPath,
		Profile:      &meta,
		BaseURL:      h.baseURL(),
		APIKey:       h.cfg.GetModelToken(),
	})
	return nil, path, err
}

// baseURL is the gateway address the resolver writes into the launch env.
func (h *Host) baseURL() string {
	port := h.cfg.GetServerPort()
	if port == 0 {
		port = 12580
	}
	return fmt.Sprintf("http://%s:%d", h.cfg.GetServerHost(), port)
}

func (h *Host) LaunchMCP(_ context.Context, profile string) (string, error) {
	if profile == "" {
		return agent.MaterializeCCDefaultMCPConfig(h.cfg, h.baseURL())
	}
	meta, ok := h.cfg.GetProfile(typ.ScenarioClaudeCode, profile)
	if !ok {
		return "", fmt.Errorf("Claude Code profile %q not found", profile)
	}
	port := h.cfg.GetServerPort()
	if port == 0 {
		port = 12580
	}
	baseURL := fmt.Sprintf("http://%s:%d", h.cfg.GetServerHost(), port)
	return agent.MaterializeCCProfileMCPConfig(h.cfg, baseURL, meta)
}

// CheckLaunch accepts the default tier always, and a named tier only where
// the profile routes tiers separately: under a unified profile every tier is
// the same model, so choosing one would change nothing.
func (h *Host) CheckLaunch(ctx context.Context, profile, model string) error {
	env, err := h.claudeEnv(ctx, profile)
	if err != nil {
		return fmt.Errorf("profile %q: %w", profile, err)
	}
	if model == "" {
		return nil
	}
	if !slices.Contains(agent.ClaudeCodeTierAliases, model) {
		return fmt.Errorf("unknown model tier %q", model)
	}
	if agent.ClaudeCodeTiersFromEnv(env).Unified {
		return errors.New("this profile routes every tier to one model; edit its rules to change it")
	}
	return nil
}

// claudeEnv is the env Claude Code is given under profile, so its tiers are
// exactly what the process will request.
func (h *Host) claudeEnv(ctx context.Context, profile string) (map[string]string, error) {
	req := agent.AgentConfigRequest{
		Preset:       agent.AgentConfigProjectDefault,
		ScenarioPath: string(typ.ScenarioClaudeCode),
		BaseURL:      h.baseURL(),
		APIKey:       h.cfg.GetModelToken(),
	}
	if profile != "" {
		meta, ok := h.cfg.GetProfile(typ.ScenarioClaudeCode, profile)
		if !ok {
			return nil, fmt.Errorf("Claude Code profile %q not found", profile)
		}
		req.Preset = agent.AgentConfigProfile
		req.ScenarioPath = string(typ.ProfiledScenarioName(typ.ScenarioClaudeCode, meta.ID))
		req.Profile = &meta
	}
	resolved, err := agent.ResolveAgentConfig(h.cfg, req)
	if err != nil {
		return nil, err
	}
	return resolved.Env, nil
}

// HandoffLaunch goes through tingly-box (`cc`, or `profile <id>`), by
// absolute path, so the terminal routes through the same gateway and
// settings the web turns used, with no token in the command.
func (h *Host) HandoffLaunch(profile string) []string {
	if profile != "" {
		return []string{selfExecutable(), "profile", profile}
	}
	return []string{selfExecutable(), "cc"}
}

// selfExecutable works whether tingly-box is on PATH, run through npx, or
// started from a build directory.
func selfExecutable() string {
	exe, err := os.Executable()
	if err != nil {
		return "tingly-box"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}
