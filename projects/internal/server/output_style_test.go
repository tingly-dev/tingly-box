package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The output style has its own route, next to the coordinator prompt: the
// editor gets the presets' texts from the server, and the project JSON lists
// carry stays free of the custom text.
func TestOutputStyleRoute(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Style"}, &p))
	path := "/projects/" + p.ID + "/output-style"

	var got map[string]any
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, "", got["style"], "off by default")
	assert.Equal(t, "", got["text"])
	assert.Equal(t, "", got["scope"])
	assert.NotZero(t, got["max_length"])
	presets, _ := got["presets"].([]any)
	var ids []string
	for _, x := range presets {
		m := x.(map[string]any)
		ids = append(ids, m["id"].(string))
		assert.NotEmpty(t, m["text"])
	}
	assert.Equal(t, []string{"concise", "detailed", "report"}, ids)

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"style": "custom", "text": "Answer in haiku.", "scope": "threads"}, &got))
	assert.Equal(t, "custom", got["style"])
	assert.Equal(t, "Answer in haiku.", got["text"])
	assert.Equal(t, "threads", got["scope"])

	var raw map[string]any
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &raw))
	proj, _ := raw["project"].(map[string]any)
	assert.Equal(t, "custom", proj["output_style"], "the project shows which style is on")
	assert.Equal(t, "threads", proj["output_style_scope"])
	for k, v := range proj {
		if s, ok := v.(string); ok {
			assert.NotEqual(t, "Answer in haiku.", s, "the project JSON does not carry the text (%s)", k)
		}
	}

	// A settings form saving other fields keeps it.
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"goal": "ship"}, nil))
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, "custom", got["style"])
	assert.Equal(t, "Answer in haiku.", got["text"])

	var e map[string]any
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"style": "chatty"}, &e))
	assert.Contains(t, e["error"], "unknown output style")
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"style": "custom", "text": strings.Repeat("x", 4001)}, &e))
	assert.Contains(t, e["error"], "more than")

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"style": "", "text": "Answer in haiku."}, &got))
	assert.Equal(t, "", got["style"], "off again, the custom text kept for later")
	assert.Equal(t, "Answer in haiku.", got["text"])
}

// The project defaults carry the output style: a new project starts with it.
func TestOutputStyleInTheProjectDefaults(t *testing.T) {
	_, c := newServer(t, nil)
	path := "/projects/defaults/output-style"

	var got map[string]any
	require.Equal(t, 200, c.do("GET", path, nil, &got))
	assert.Equal(t, "", got["style"])
	assert.NotEmpty(t, got["presets"])

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"style": "concise", "scope": "threads"}, &got))
	assert.Equal(t, "concise", got["style"])
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"style": "nope"}, nil))
	assert.Equal(t, 400, c.do("PUT", path, map[string]any{"style": "custom", "text": ""}, nil))

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Fresh"}, &p))
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/output-style", nil, &got))
	assert.Equal(t, "concise", got["style"], "a new project starts from the default style")
	assert.Equal(t, "threads", got["scope"])

	require.Equal(t, 200, c.do("PUT", path, map[string]any{"style": ""}, &got))
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/output-style", nil, &got))
	assert.Equal(t, "concise", got["style"], "an existing project keeps what it started with")
}
