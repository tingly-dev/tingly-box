package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The removed `cc` command names the profile command that does the same.
func TestCCRemovedHint(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "tingly-box profile default"},
		{[]string{"--resume", "abc"}, "tingly-box profile default --resume abc"},
		{[]string{"--profile", "p1", "-p", "hi"}, "tingly-box profile p1 -p hi"},
		{[]string{"--profile=work"}, "tingly-box profile work"},
		{[]string{"--port", "12581", "--model", "opus"}, "tingly-box profile --port 12581 default --model opus"},
		{[]string{"--port=12581", "--profile", "p2"}, "tingly-box profile --port 12581 p2"},
		{[]string{"say 'hi there'"}, `tingly-box profile default 'say '"'"'hi there'"'"''`},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, ccRemovedHint(c.args), "args %q", c.args)
	}
}

// "default" launches the main Claude Code settings; anything else names a
// profile.
func TestLookupLaunchProfile(t *testing.T) {
	cfg, err := config.NewConfigWithDir(t.TempDir())
	require.NoError(t, err)
	work, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	require.NoError(t, err)

	for _, ident := range []string{"default", "Default", "DEFAULT"} {
		meta, ok := lookupLaunchProfile(cfg, ident)
		assert.True(t, ok, ident)
		assert.Nil(t, meta, "%s is the main settings, not a profile", ident)
	}
	for _, ident := range []string{"work", work.ID} {
		meta, ok := lookupLaunchProfile(cfg, ident)
		require.True(t, ok, ident)
		require.NotNil(t, meta)
		assert.Equal(t, work.ID, meta.ID)
	}
	_, ok := lookupLaunchProfile(cfg, "nope")
	assert.False(t, ok)
}
