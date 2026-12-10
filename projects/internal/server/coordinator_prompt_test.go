package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The coordinator prompt has its own route: the project JSON lists carry
// stays small, and the editor gets the built-in text to start from.
func TestCoordinatorPromptRoute(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Prompt"}, &p))
	path := "/projects/" + p.ID + "/coordinator-prompt"

	var got map[string]any
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, false, got["custom"])
	assert.Equal(t, got["default"], got["prompt"])
	assert.Contains(t, got["default"], "project coordinator")
	assert.NotZero(t, got["max_length"])

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"prompt": "Be terse."}, &got))
	assert.Equal(t, true, got["custom"])
	assert.Equal(t, "Be terse.", got["prompt"])

	var raw map[string]any
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			assert.NotEqual(t, "Be terse.", s, "the project JSON does not carry the prompt (%s)", k)
		}
	}

	// A settings form saving other fields keeps it.
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"goal": "ship"}, nil))
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, "Be terse.", got["prompt"])

	var e map[string]any
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"prompt": strings.Repeat("x", 32001)}, &e))
	assert.Contains(t, e["error"], "more than")

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"prompt": ""}, &got))
	assert.Equal(t, false, got["custom"], "empty goes back to the built-in prompt")
}

// The project defaults carry the coordinator prompt too: a new project
// starts with it, and it has its own route like a project's.
func TestCoordinatorPromptInTheProjectDefaults(t *testing.T) {
	_, c := newServer(t, nil)
	path := "/projects/defaults/coordinator-prompt"

	var got map[string]any
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, false, got["custom"])
	assert.Equal(t, got["default"], got["prompt"])

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"prompt": "Defaults say: be terse."}, &got))
	assert.Equal(t, true, got["custom"])

	var e map[string]any
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"prompt": strings.Repeat("x", 32001)}, &e))

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Fresh"}, &p))
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/coordinator-prompt", nil, &got))
	assert.Equal(t, "Defaults say: be terse.", got["prompt"], "a new project starts from the default prompt")

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"prompt": ""}, &got))
	assert.Equal(t, false, got["custom"])
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/coordinator-prompt", nil, &got))
	assert.Equal(t, "Defaults say: be terse.", got["prompt"], "an existing project keeps what it started with")
}
