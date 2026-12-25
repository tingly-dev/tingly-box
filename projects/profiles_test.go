package projects_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

// profileHost is a host with launch profiles: one, "work".
type profileHost struct{ fakeHost }

func (profileHost) LaunchProfiles(context.Context) ([]projects.LaunchProfile, error) {
	return []projects.LaunchProfile{{ID: "work", Name: "Work"}}, nil
}

func (profileHost) ProfileModels(_ context.Context, profile string) (projects.LaunchModels, error) {
	if profile != "" && profile != "work" {
		return projects.LaunchModels{}, projects.ErrProfileNotFound
	}
	return projects.LaunchModels{Tiers: []projects.LaunchModelTier{{Alias: "", Model: profile + "-default", ProviderName: "P"}}}, nil
}

func (profileHost) ProfileRoute(_ context.Context, profile, tier, model string) (projects.LaunchRoute, error) {
	if profile != "" && profile != "work" {
		return projects.LaunchRoute{}, projects.ErrProfileNotFound
	}
	return projects.LaunchRoute{RequestedModel: profile + "/" + tier + "/" + model, Quota: []projects.LaunchQuota{{Type: "session", Text: "60% left"}}}, nil
}

func mount(t *testing.T, h projects.Host) *gin.Engine {
	t.Helper()
	app, err := projects.New(projects.Options{Host: h})
	require.NoError(t, err)
	t.Cleanup(func() { _ = app.Close() })
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	app.Register(swagger.NewRouteManager(engine).NewGroup("api", "v1", ""))
	return engine
}

// The profile API answers from the host's ProfileSource.
func TestProfileAPIFromTheHost(t *testing.T) {
	engine := mount(t, profileHost{})
	w := call(engine, "GET", "/api/v1/projects/profiles", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"profiles":[{"id":"work","name":"Work"}]}`, w.Body.String())

	w = call(engine, "GET", "/api/v1/projects/profiles/models?profile=work", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"unified":false,"tiers":[{"alias":"","model":"work-default","provider_name":"P"}]}`, w.Body.String())

	w = call(engine, "GET", "/api/v1/projects/profiles/route?profile=work&tier=opus&model=m", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"requested_model":"work/opus/m"`)
	assert.Contains(t, w.Body.String(), `"60% left"`)

	for _, path := range []string{"/api/v1/projects/profiles/models?profile=nope", "/api/v1/projects/profiles/route?profile=nope"} {
		w = call(engine, "GET", path, "")
		assert.Equal(t, http.StatusNotFound, w.Code, path)
		assert.JSONEq(t, `{"error":"profile not found"}`, w.Body.String(), path)
	}
}

// A host without profiles (the standalone binary) serves the same routes:
// no profiles, no tiers, no route, and any named profile is unknown.
func TestProfileAPIWithoutProfiles(t *testing.T) {
	engine := mount(t, fakeHost{})
	for path, want := range map[string]string{
		"/api/v1/projects/profiles":        `{"profiles":[]}`,
		"/api/v1/projects/profiles/models": `{"unified":false,"tiers":[]}`,
		"/api/v1/projects/profiles/route":  `{"quota":[]}`,
	} {
		w := call(engine, "GET", path, "")
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.JSONEq(t, want, w.Body.String(), path)
	}
	assert.Equal(t, http.StatusNotFound, call(engine, "GET", "/api/v1/projects/profiles/models?profile=work", "").Code)
}
