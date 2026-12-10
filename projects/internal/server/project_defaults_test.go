package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

type defaultsBody struct {
	Defaults db.Project `json:"defaults"`
	Builtin  db.Project `json:"builtin"`
}

// The project defaults are read with GET, changed with PATCH (the settings
// part of a project's PATCH, with the same checks) and restored to the
// built-in values with DELETE (.design/project-defaults.md).
func TestProjectDefaultsOverTheAPI(t *testing.T) {
	_, c, _ := newServerWithService(t, nil)

	var got defaultsBody
	require.Equal(t, 200, c.do("GET", "/projects/defaults", nil, &got))
	assert.Equal(t, "auto", got.Defaults.ThreadPermissionMode)
	assert.Equal(t, db.DefaultMaxRunningThreads, got.Defaults.MaxRunningThreads)
	assert.Equal(t, got.Builtin, got.Defaults)

	require.Equal(t, 200, c.do("PATCH", "/projects/defaults", map[string]any{
		"thread_permission_mode": "acceptEdits", "max_running_threads": 6,
		"auto_start_requests": true, "github_auto": []string{"publish"}, "skills_home_off": true,
	}, &got))
	assert.Equal(t, "acceptEdits", got.Defaults.ThreadPermissionMode)
	assert.Equal(t, 6, got.Defaults.MaxRunningThreads)
	assert.True(t, got.Defaults.AutoStartRequests)
	assert.Equal(t, []string{"publish"}, got.Defaults.GitHubAuto)
	assert.True(t, got.Defaults.SkillsHomeOff)
	assert.Equal(t, "auto", got.Builtin.ThreadPermissionMode, "the built-in values do not move")

	// A second PATCH changes only what it names.
	require.Equal(t, 200, c.do("PATCH", "/projects/defaults", map[string]any{"thread_effort": "high"}, &got))
	assert.Equal(t, "high", got.Defaults.ThreadEffort)
	assert.Equal(t, 6, got.Defaults.MaxRunningThreads)

	// The same checks as a project's settings.
	assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", map[string]any{"thread_permission_mode": "yolo"}, nil))
	assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", map[string]any{"max_running_threads": 0}, nil))
	assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", map[string]any{"github_auto": []string{"nope"}}, nil))
	// What belongs to one project is not a default.
	for _, field := range []map[string]any{
		{"name": "x"}, {"goal": "x"}, {"instructions": "x"}, {"repos": []string{"/x"}},
		{"disable_worktree": true}, {"starred": true}, {"paused": true}, {"archived": true},
	} {
		assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", field, nil), "%v", field)
	}
	require.Equal(t, 200, c.do("GET", "/projects/defaults", nil, &got))
	assert.Equal(t, "high", got.Defaults.ThreadEffort, "a refused PATCH changes nothing")

	require.Equal(t, 200, c.do("DELETE", "/projects/defaults", nil, &got))
	assert.Equal(t, got.Builtin, got.Defaults)

	// The route does not shadow a project's own.
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, nil))
}
