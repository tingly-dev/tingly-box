package projects

import (
	"context"
	"errors"

	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
)

// Tingly Box serves Projects' profile API (.design/remote-hosts.md D15) with
// its claude_code profiles and the scenario module's own tier listing and
// route resolution: the services behind GET /scenario/claude_code/models and
// /route, so the Projects pages and the scenario pages read one answer.

// ProfileServices is the scenario module's half: its tier listing and route
// resolution (scenario.Handler).
type ProfileServices interface {
	ClaudeCodeModels(ctx context.Context, profileID string) (scenario.ClaudeCodeModelsData, error)
	ClaudeCodeRoute(ctx context.Context, profileID, tier, model string) (scenario.ClaudeCodeRouteResponse, error)
}

var _ projectsapp.ProfileSource = (*Host)(nil)

// WithProfiles names the scenario services the profile API answers from;
// without them Projects offers the profiles with no tiers or route.
func (h *Host) WithProfiles(s ProfileServices) *Host {
	h.profiles = s
	return h
}

// LaunchProfiles lists the claude_code profiles.
func (h *Host) LaunchProfiles(context.Context) ([]projectsapp.LaunchProfile, error) {
	list := h.cfg.GetProfiles(typ.ScenarioClaudeCode)
	out := make([]projectsapp.LaunchProfile, 0, len(list))
	for _, p := range list {
		out = append(out, projectsapp.LaunchProfile{ID: p.ID, Name: p.Name})
	}
	return out, nil
}

// ProfileModels lists the tiers of the main claude_code routing or a profile.
func (h *Host) ProfileModels(ctx context.Context, profile string) (projectsapp.LaunchModels, error) {
	if h.profiles == nil {
		return projectsapp.LaunchModels{}, nil
	}
	data, err := h.profiles.ClaudeCodeModels(ctx, profile)
	if err != nil {
		return projectsapp.LaunchModels{}, profileErr(err)
	}
	out := projectsapp.LaunchModels{Unified: data.Unified, Tiers: make([]projectsapp.LaunchModelTier, 0, len(data.Tiers))}
	for _, t := range data.Tiers {
		out.Tiers = append(out.Tiers, projectsapp.LaunchModelTier{Alias: t.Alias, Model: t.Model, ProviderName: t.ProviderName, ProviderModel: t.ProviderModel})
	}
	return out, nil
}

// ProfileRoute is where a session's next request goes, with its quota.
func (h *Host) ProfileRoute(ctx context.Context, profile, tier, model string) (projectsapp.LaunchRoute, error) {
	if h.profiles == nil {
		return projectsapp.LaunchRoute{}, nil
	}
	r, err := h.profiles.ClaudeCodeRoute(ctx, profile, tier, model)
	if err != nil {
		return projectsapp.LaunchRoute{}, profileErr(err)
	}
	out := projectsapp.LaunchRoute{Scenario: r.Scenario, RequestedModel: r.RequestedModel, ProviderName: r.ProviderName, ProviderModel: r.ProviderModel, Quota: make([]projectsapp.LaunchQuota, 0, len(r.Quota))}
	for _, q := range r.Quota {
		out.Quota = append(out.Quota, projectsapp.LaunchQuota{
			Type: q.Type, Balance: q.Balance, Text: q.Text, UsedPercent: q.UsedPercent,
			ResetsAt: q.ResetsAt, LimitReached: q.LimitReached, Freshness: q.Freshness, FetchedAt: q.FetchedAt,
		})
	}
	return out, nil
}

func profileErr(err error) error {
	if errors.Is(err, scenario.ErrProfileNotFound) {
		return projectsapp.ErrProfileNotFound
	}
	return err
}
