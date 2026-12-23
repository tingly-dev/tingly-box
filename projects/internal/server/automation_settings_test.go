package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The Automation tab saves auto-start and the thread auto-answer default
// through PATCH; both are off/empty for a new project, and an unknown
// auto-answer value is refused.
func TestAutomationSettingsOverTheAPI(t *testing.T) {
	_, c, _ := newServerWithService(t, nil)

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Auto"}, &p))
	assert.False(t, p.AutoStartRequests, "auto-start is off for a new project")
	assert.Empty(t, p.ThreadAutoAnswer)

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_requests": true, "thread_auto_answer": "delay:10"}, &p))
	assert.True(t, p.AutoStartRequests)
	assert.Equal(t, "delay:10", p.ThreadAutoAnswer)

	assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"thread_auto_answer": "sometimes"}, nil))

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"auto_start_requests": false, "thread_auto_answer": ""}, &p))
	assert.False(t, p.AutoStartRequests)
	assert.Empty(t, p.ThreadAutoAnswer)
}
