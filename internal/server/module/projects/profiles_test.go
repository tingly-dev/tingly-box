package projects

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
)

// Projects' profile API answers with Tingly Box's claude_code profiles and the
// scenario module's own tier listing and route (.design/remote-hosts.md D15).
func TestHostServesTheProfileAPI(t *testing.T) {
	cfg := newConfig(t)
	p, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	require.NoError(t, err)
	svc := scenario.NewHandler(cfg, nil)
	h := NewHost(cfg).WithProfiles(svc)
	ctx := context.Background()

	list, err := h.LaunchProfiles(ctx)
	require.NoError(t, err)
	assert.Equal(t, []projectsapp.LaunchProfile{{ID: p.ID, Name: "work"}}, list)

	want, err := svc.ClaudeCodeModels(ctx, p.ID)
	require.NoError(t, err)
	got, err := h.ProfileModels(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, got.Tiers, len(want.Tiers))
	for i := range want.Tiers {
		assert.Equal(t, want.Tiers[i].Alias, got.Tiers[i].Alias)
		assert.Equal(t, want.Tiers[i].Model, got.Tiers[i].Model)
	}

	route, err := h.ProfileRoute(ctx, p.ID, "", "fallback")
	require.NoError(t, err)
	wantRoute, err := svc.ClaudeCodeRoute(ctx, p.ID, "", "fallback")
	require.NoError(t, err)
	assert.Equal(t, wantRoute.RequestedModel, route.RequestedModel)
	assert.NotNil(t, route.Quota)

	_, err = h.ProfileModels(ctx, "nope")
	assert.True(t, errors.Is(err, projectsapp.ErrProfileNotFound), err)
	_, err = h.ProfileRoute(ctx, "nope", "", "")
	assert.True(t, errors.Is(err, projectsapp.ErrProfileNotFound), err)
}

func TestHostProfileSlotLaunch(t *testing.T) {
	cfg := newConfig(t)
	p, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	require.NoError(t, err)
	h := NewHost(cfg).WithProfiles(scenario.NewHandler(cfg, nil))
	ctx := context.Background()
	scope := typ.ProfiledScenarioName(typ.ScenarioClaudeCode, p.ID)

	checkShared := func() {
		t.Helper()
		models, err := h.ProfileModels(ctx, p.ID)
		require.NoError(t, err)
		require.Len(t, models.Tiers, 1)
		require.NoError(t, h.CheckLaunch(ctx, p.ID, ""))
		require.ErrorContains(t, h.CheckLaunch(ctx, p.ID, "opus"), "one model")
	}
	checkShared()
	_, err = cfg.SetClaudeCodeSlot(scope, "opus", true)
	require.NoError(t, err)
	models, err := h.ProfileModels(ctx, p.ID)
	require.NoError(t, err)
	require.Greater(t, len(models.Tiers), 1)
	assert.Equal(t, "opus", models.Tiers[1].Alias)
	assert.NotEqual(t, models.Tiers[0].Model, models.Tiers[1].Model)
	require.NoError(t, h.CheckLaunch(ctx, p.ID, "opus"))

	_, err = cfg.SetClaudeCodeSlot(scope, "opus", false)
	require.NoError(t, err)
	checkShared()
}
