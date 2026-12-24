package toolconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The user's settings.json wins: only a real flip, or a file with no choice,
// rewrites the Co-Authored-By keys.
func TestCoAuthoredByToWrite(t *testing.T) {
	on, off := true, false
	cases := []struct {
		name               string
		requested, current *bool
		wantInclude        bool
		wantWrite          bool
	}{
		{"fresh file, no choice: tb default off", nil, nil, false, true},
		{"fresh file, user turns on", &on, nil, true, true},
		{"no choice keeps the file's on", nil, &on, false, false},
		{"no choice keeps the file's off", nil, &off, false, false},
		{"same as file: untouched", &off, &off, false, false},
		{"flip on to off", &off, &on, false, true},
		{"flip off to on", &on, &off, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			include, write := coAuthoredByToWrite(tc.requested, tc.current)
			assert.Equal(t, tc.wantWrite, write)
			if write {
				assert.Equal(t, tc.wantInclude, include)
			}
		})
	}
}

// A settings file tb has not applied gets tb's defaults for what it does not
// set; in one tb applied, a missing preference was cleared and stays cleared.
func TestAppliedMainClaudeCodeApply_DefaultsOnlyBeforeTheFirstApply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".claude", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))

	require.NoError(t, os.WriteFile(path, []byte(`{"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000"}}`), 0o644))
	req, exists, err := AppliedMainClaudeCodeApply()
	require.NoError(t, err)
	assert.True(t, exists)
	assert.Equal(t, "64000", req.Prefs.ClaudeCodeMaxOutputTokens)
	assert.Equal(t, "1", req.Prefs.DisableTelemetry, "tb default for a file tb has not applied")

	require.NoError(t, os.WriteFile(path, []byte(`{"env":{"ANTHROPIC_BASE_URL":"http://localhost:12580/tingly/claude_code","CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000"}}`), 0o644))
	req, _, err = AppliedMainClaudeCodeApply()
	require.NoError(t, err)
	assert.Equal(t, "", req.Prefs.DisableTelemetry, "cleared in a file tb applied")
}
