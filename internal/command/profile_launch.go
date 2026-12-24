package command

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// defaultProfile names the launch with the main Claude Code settings (no
// named profile): `tingly-box profile default`. typ.ValidateProfileName
// reserves the name.
const defaultProfile = "default"

// lookupLaunchProfile resolves what `tingly-box profile <ident>` launches:
// nil for "default" (the main settings), the profile otherwise; ok is false
// when no profile matches.
func lookupLaunchProfile(cfg *config.Config, ident string) (meta *typ.ProfileMeta, ok bool) {
	if strings.EqualFold(ident, defaultProfile) {
		return nil, true
	}
	id, err := cfg.ResolveProfileNameOrID(profileScenario, ident)
	if err != nil || id == "" {
		return nil, false
	}
	found, ok := cfg.GetProfile(profileScenario, id)
	if !ok {
		return nil, false
	}
	return &found, true
}

// launchClaudeCode writes the launch's settings and MCP config, then execs
// claude: profile nil is the default launch. If portOverride > 0, it takes
// precedence over the running server's port.
func launchClaudeCode(appManager *app.AppManager, profileMeta *typ.ProfileMeta, portOverride int, claudeArgs []string) error {
	globalConfig := appManager.GetGlobalConfig()
	scenario := profileScenario
	var profileID string
	if profileMeta != nil {
		profileID = profileMeta.ID
	}

	// Build the scenario path (with or without profile)
	scenarioPath := string(scenario)
	if profileID != "" {
		scenarioPath = string(typ.ProfiledScenarioName(scenario, profileID))
	}

	// Build base URL and token. Without an explicit --port, prefer the port
	// the running server actually listens on (runtime port file) over the
	// configured default, so `--port` at server start doesn't need repeating.
	baseURL := appManager.RuntimeBaseURLWithPort(portOverride)
	apiKey := globalConfig.GetModelToken()

	// Build settings file. A profile uses its ID; the default (main settings)
	// launch uses "default", a stable name so the file is reused across runs.
	// Both go through the one resolver/materializer.
	var settingsPath string
	var err error
	agentReq := toolconfig.AgentConfigRequest{ScenarioPath: scenarioPath, BaseURL: baseURL, APIKey: apiKey}
	if profileMeta != nil {
		agentReq.Preset = toolconfig.AgentConfigProfile
		agentReq.Profile = profileMeta
	} else {
		agentReq.Preset = toolconfig.AgentConfigDefault
	}
	if _, settingsPath, err = toolconfig.MaterializeAgentConfig(globalConfig, agentReq); err != nil {
		return err
	}

	// Discover claude binary
	variant, err := claude.FindClaudeCLI(context.Background())
	if err != nil {
		return fmt.Errorf("claude CLI not found: %w", err)
	}

	// The MCP profile the user chose, as an ordinary MCP server next to the
	// user's own (not strict). A named profile uses only its own choice and
	// never inherits the main claude_code scenario's, like every other plugin.
	// Always materialized: with no choice it removes the previous run's file,
	// which holds the MCP token.
	var mcpConfigPath string
	if profileMeta != nil {
		mcpConfigPath, err = toolconfig.MaterializeCCProfileMCPConfig(globalConfig, baseURL, *profileMeta)
	} else {
		mcpConfigPath, err = toolconfig.MaterializeCCDefaultMCPConfig(globalConfig, baseURL)
	}
	if err != nil {
		return err
	}

	execArgs := ccExecArgs(mcpConfigPath, settingsPath, claudeArgs)

	// Exec replaces current process (on Windows, which has no true exec(),
	// this instead starts the child detached and exits immediately) so
	// tingly-box does not remain resident for the claude session.
	binPath := variant.Path
	//nolint:gosec // intentional exec of user-installed CLI
	if err := execReplace(binPath, execArgs, os.Environ()); err != nil {
		return fmt.Errorf("failed to run claude CLI: %w", err)
	}
	return nil
}

// ccExecArgs builds claude's arguments: [--mcp-config <file>] --settings
// <file>, then the passthrough. --mcp-config takes several values, so it goes
// before another flag rather than next to the passthrough, where it would
// swallow a prompt.
func ccExecArgs(mcpConfigPath, settingsPath string, claudeArgs []string) []string {
	var args []string
	if mcpConfigPath != "" {
		args = append(args, "--mcp-config", mcpConfigPath)
	}
	args = append(args, "--settings", settingsPath)
	return append(args, claudeArgs...)
}

// selectProfileInteractive lists "default" (the main settings) and the
// profiles, and prompts the user to pick one (see matchProfileInput for
// accepted input; "0", "default" or Enter picks default; re-prompts up to 3
// times on bad input). notFoundName is the profile name/ID the user
// originally requested, used only in messaging. Returns the picked profile ID
// or "default".
func selectProfileInteractive(profiles []typ.ProfileMeta, notFoundName string) (string, error) {
	if notFoundName != "" {
		fmt.Fprintf(os.Stderr, "Profile '%s' not found. Available profiles:\n", notFoundName)
	} else {
		fmt.Fprintln(os.Stderr, "Available profiles:")
	}
	fmt.Fprintf(os.Stderr, "  [0] %s (the main Claude Code settings)\n", defaultProfile)
	for _, p := range profiles {
		fmt.Fprintf(os.Stderr, "  [%s] %s\n", p.ID, p.Name)
	}

	scanner := bufio.NewScanner(os.Stdin)
	const maxAttempts = 3
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		fmt.Fprintf(os.Stderr, "Select profile (ID, number or name; Enter or 0 for %s): ", defaultProfile)
		if !scanner.Scan() {
			return "", fmt.Errorf("no input")
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line == "0" || strings.EqualFold(line, defaultProfile) {
			return defaultProfile, nil
		}
		id, err := matchProfileInput(profiles, line)
		if err == nil {
			return id, nil
		}
		lastErr = err
		fmt.Fprintf(os.Stderr, "  %v\n", err)
	}
	return "", lastErr
}

// matchProfileInput resolves free-form input to a profile ID, in order:
//  1. exact ID or name (case-insensitive);
//  2. pure digits N -> ID "pN", strictly (not a list position, so it stays
//     stable when profiles are deleted, and never falls back to fuzzy);
//  3. a unique ID/name prefix, then a unique substring.
func matchProfileInput(profiles []typ.ProfileMeta, input string) (string, error) {
	for _, p := range profiles {
		if strings.EqualFold(p.ID, input) || strings.EqualFold(p.Name, input) {
			return p.ID, nil
		}
	}
	if n, err := strconv.Atoi(input); err == nil {
		id := fmt.Sprintf("p%d", n)
		for _, p := range profiles {
			if p.ID == id {
				return p.ID, nil
			}
		}
		return "", fmt.Errorf("no profile with ID %s", id)
	}

	lower := strings.ToLower(input)
	for _, match := range []func(s string) bool{
		func(s string) bool { return strings.HasPrefix(s, lower) },
		func(s string) bool { return strings.Contains(s, lower) },
	} {
		var hits []typ.ProfileMeta
		for _, p := range profiles {
			if match(strings.ToLower(p.ID)) || match(strings.ToLower(p.Name)) {
				hits = append(hits, p)
			}
		}
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0].ID, nil
		default:
			names := make([]string, len(hits))
			for i, h := range hits {
				names[i] = h.Name
			}
			return "", fmt.Errorf("'%s' is ambiguous: matches %s", input, strings.Join(names, ", "))
		}
	}
	return "", fmt.Errorf("no profile matches '%s'", input)
}
