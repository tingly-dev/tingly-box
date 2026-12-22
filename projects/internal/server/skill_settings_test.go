package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The Skills tab saves its two switches through PATCH and reads the sources
// from GET /projects/{id}/skill-sources. Both switches are on (the fields
// read false) for a new project.
func TestSkillSettingsOverTheAPI(t *testing.T) {
	_, c, _ := newServerWithService(t, nil)

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Skills"}, &p))
	assert.False(t, p.SkillsRepoOff)
	assert.False(t, p.SkillsHomeOff)

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"skills_repo_off": true}, &p))
	assert.True(t, p.SkillsRepoOff)
	assert.False(t, p.SkillsHomeOff, "the other switch is untouched")

	var got struct {
		Sources []struct {
			Scope   string `json:"scope"`
			Kind    string `json:"kind"`
			Path    string `json:"path"`
			Enabled bool   `json:"enabled"`
			Count   int    `json:"count"`
		} `json:"sources"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/skill-sources", nil, &got))
	scopes := map[string]bool{}
	for _, s := range got.Sources {
		scopes[s.Scope] = true
	}
	assert.True(t, scopes["project"], "the project's own folders are always listed")
	assert.Equal(t, 404, c.do("GET", "/projects/nope/skill-sources", nil, nil))
}
