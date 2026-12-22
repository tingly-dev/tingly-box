package command

import (
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

// ============== Kong Command Structures ==============

// ProfileCmdKong is the Kong command for managing and using Claude Code profiles.
// It is also reachable via the `use` alias (`tb use p1`), the shorthand for
// the common "launch with this profile" case.
//
// Management mode:
//
//	tingly-box profile --list             → list all profiles (non-interactive)
//	tingly-box profile --show p1          → show profile details ("default": the main settings)
//
// Launch mode:
//
//	tingly-box profile                    → list profiles (interactive on TTY, select to launch)
//	tingly-box profile default            → launch Claude Code with the main settings (no profile)
//	tingly-box profile p1                 → launch Claude Code with profile p1
//	tingly-box use p1                     → same as above, via the `use` alias
//	tingly-box profile --port 12580 p1    → launch Claude Code with profile p1 on port 12580
//	tingly-box profile p1 --model opus    → launch with profile p1, passing --model opus to Claude
//	tingly-box profile p1 -p hi           → launch with profile p1, using Claude's print mode
//
// Put tingly-box flags before the profile name; after the profile name, flags are
// treated as Claude Code arguments. A literal '--' still works for compatibility.
type ProfileCmdKong struct {
	List      bool     `kong:"flag,name='list',help='List all profiles (non-interactive)'"`
	Show      bool     `kong:"flag,name='show',help='Show profile details instead of launching'"`
	Port      int      `kong:"flag,name='port',help='Connect to tingly-box on the specified port (default: detected from running server, else config)'"`
	ProfileID string   `kong:"arg,optional,help='Profile name or ID to launch Claude Code with'"`
	Args      []string `kong:"arg,optional,passthrough='all',help='Additional arguments to pass to Claude Code (e.g., --model opus)'"`
}

func (p *ProfileCmdKong) Run(appManager *app.AppManager) error {
	// Validate: --list and --show are mutually exclusive
	if p.List && p.Show {
		return fmt.Errorf("--list and --show are mutually exclusive")
	}

	if p.Show {
		if p.ProfileID == "" {
			// Show all profiles then let user pick one
			return profileShowInteractive(appManager)
		}
		return profileShow(appManager, p.ProfileID)
	}

	if p.List {
		return profileList(appManager)
	}

	// No flags: either launch with the provided profile, or show interactive list
	if p.ProfileID != "" {
		return profileUse(appManager, p.ProfileID, p.Port, p.Args)
	}

	// No positional arg: interactive mode (lists profiles + prompt)
	// Note: In interactive mode, we don't support additional Claude args
	if len(p.Args) > 0 {
		return fmt.Errorf("additional arguments are only supported when a profile is specified")
	}
	return profileLaunchInteractive(appManager, p.Port)
}

// ============== Business Logic ==============

const profileScenario = typ.ScenarioClaudeCode

// profileList prints all profiles for the claude_code scenario.
func profileList(appManager *app.AppManager) error {
	profiles := usecase.NewProfileUseCase(appManager.GetGlobalConfig()).List(usecase.ListProfilesRequest{
		Scenario: profileScenario,
	}).Profiles

	cfg := appManager.GetGlobalConfig()
	fmt.Println("Claude Code profiles:")
	fmt.Printf("  %s  %-20s %s\n", "--", defaultProfile+" (main settings)", slotsLabel(cfg, profileScenario))
	if len(profiles) == 0 {
		fmt.Println("No named profiles; create them in the Web UI ('tingly-box open').")
	}
	for _, p := range profiles {
		fmt.Printf("  %s  %-20s %s\n", p.ID, p.Name, profileSlotsLabel(cfg, p))
	}
	return nil
}

// profileSlotsLabel describes how a profile routes Claude Code's model slots:
// "default", or "default + haiku, subagent" for slots with a rule of their own.
func profileSlotsLabel(cfg *config.Config, p typ.ProfileMeta) string {
	return slotsLabel(cfg, typ.ProfiledScenarioName(profileScenario, p.ID))
}

// slotsLabel is profileSlotsLabel for a scenario: the main claude_code one,
// or a profile's.
func slotsLabel(cfg *config.Config, scenario typ.RuleScenario) string {
	slots := cfg.ClaudeCodeSlots(scenario)
	if len(slots) == 0 {
		return "default"
	}
	return "default + " + strings.Join(slots, ", ")
}

// profileShow prints a profile's routing, or the main settings' for
// "default". An unknown name lists the profiles to pick from.
func profileShow(appManager *app.AppManager, nameOrID string) error {
	cfg := appManager.GetGlobalConfig()
	profileUC := usecase.NewProfileUseCase(cfg)
	if _, ok := lookupLaunchProfile(cfg, nameOrID); !ok {
		profiles := profileUC.List(usecase.ListProfilesRequest{Scenario: profileScenario}).Profiles
		selected, err := selectProfileInteractive(profiles, nameOrID)
		if err != nil {
			return fmt.Errorf("profile error: %w", err)
		}
		nameOrID = selected
	}
	result, err := profileUC.Get(usecase.GetProfileRequest{Scenario: profileScenario, Identifier: nameOrID})
	if err != nil {
		return err
	}

	fmt.Printf("Profile: %s (%s)\n", result.Profile.ID, result.Profile.Name)
	fmt.Printf("  Scenario: %s\n", result.Scenario)
	fmt.Printf("  Slots:    %s\n", slotsLabel(cfg, result.Scenario))
	fmt.Println("  Rules:")

	if len(result.Rules) == 0 {
		fmt.Println("    (no routing rules configured)")
	} else {
		for _, rule := range result.Rules {
			svc := "(not configured)"
			if rule.Configured {
				svc = fmt.Sprintf("%s / %s", rule.ProviderName, rule.Model)
			}
			status := "active"
			if !rule.Active {
				status = "inactive"
			}
			fmt.Printf("    %-10s %s [%s]\n", rule.RequestModel, svc, status)
		}
	}

	return nil
}

// profileShowInteractive lists the profiles and prompts the user to pick one
// to inspect.
func profileShowInteractive(appManager *app.AppManager) error {
	profiles := usecase.NewProfileUseCase(appManager.GetGlobalConfig()).List(usecase.ListProfilesRequest{
		Scenario: profileScenario,
	}).Profiles
	selected, err := selectProfileInteractive(profiles, "")
	if err != nil {
		return err
	}
	return profileShow(appManager, selected)
}

// profileUse launches Claude Code with the named profile, or with the main
// settings for "default". An unknown name lists the profiles to pick from.
// If port > 0, it overrides the server's port; extraArgs go to Claude Code.
func profileUse(appManager *app.AppManager, nameOrID string, port int, extraArgs []string) error {
	cfg := appManager.GetGlobalConfig()
	meta, ok := lookupLaunchProfile(cfg, nameOrID)
	if !ok {
		profiles := usecase.NewProfileUseCase(cfg).List(usecase.ListProfilesRequest{Scenario: profileScenario}).Profiles
		selected, err := selectProfileInteractive(profiles, nameOrID)
		if err != nil {
			return fmt.Errorf("profile error: %w", err)
		}
		if meta, ok = lookupLaunchProfile(cfg, selected); !ok {
			return fmt.Errorf("profile %q not found", selected)
		}
	}
	return launchClaudeCode(appManager, meta, port, extraArgs)
}

// profileLaunchInteractive lists the profiles, default first, and launches
// the one picked. port > 0 overrides the server's port.
func profileLaunchInteractive(appManager *app.AppManager, port int) error {
	cfg := appManager.GetGlobalConfig()
	profiles := usecase.NewProfileUseCase(cfg).List(usecase.ListProfilesRequest{Scenario: profileScenario}).Profiles
	selected, err := selectProfileInteractive(profiles, "")
	if err != nil {
		return err
	}
	meta, ok := lookupLaunchProfile(cfg, selected)
	if !ok {
		return fmt.Errorf("profile %q not found", selected)
	}
	return launchClaudeCode(appManager, meta, port, nil)
}
