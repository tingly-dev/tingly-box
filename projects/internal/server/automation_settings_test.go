package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The Automation tab saves auto-start and the thread auto-answer default
// through PATCH; both are off/empty for a new project, and out-of-range
// values are refused.
func TestAutomationSettingsOverTheAPI(t *testing.T) {
	_, c, _ := newServerWithService(t, nil)

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Auto"}, &p))
	assert.Equal(t, 0, p.AutoStartPerDay, "auto-start is off for a new project")
	assert.Empty(t, p.ThreadAutoAnswer)

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_per_day": 3, "thread_auto_answer": "delay:10"}, &p))
	assert.Equal(t, 3, p.AutoStartPerDay)
	assert.Equal(t, "delay:10", p.ThreadAutoAnswer)

	assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_per_day": 21}, nil))
	assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_per_day": -1}, nil))
	assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"thread_auto_answer": "sometimes"}, nil))

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_per_day": 0, "thread_auto_answer": ""}, &p))
	assert.Equal(t, 0, p.AutoStartPerDay)
	assert.Empty(t, p.ThreadAutoAnswer)
}
