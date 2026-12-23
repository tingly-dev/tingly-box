package runtime

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestExpandMCPRuntimeEnvRefs(t *testing.T) {
	t.Setenv("SOME_VAR", "expanded")
	cfg := &typ.MCPRuntimeConfig{
		Sources: []typ.MCPSourceConfig{
			{
				ID:        "custom",
				Enabled:   typ.BoolPtr(true),
				Transport: "stdio",
				Env: map[string]string{
					"SOME_VAR": "${SOME_VAR}",
				},
			},
		},
	}

	_ = ExpandMCPRuntimeEnvRefs(cfg)
	require.Equal(t, "expanded", cfg.Sources[0].Env["SOME_VAR"])
}

func TestValidateEnabledMCPSourceEnvRefs(t *testing.T) {
	enabled := typ.BoolPtr(true)
	disabled := typ.BoolPtr(false)
	sources := []typ.MCPSourceConfig{
		{
			// stdio transport — env refs are validated.
			ID:        "custom-enabled",
			Enabled:   enabled,
			Transport: "stdio",
			Env: map[string]string{
				"MISSING_KEY": "${MISSING_KEY}",
			},
		},
		{
			ID:      "custom-disabled",
			Enabled: disabled,
			Env: map[string]string{
				"MISSING_KEY": "${MISSING_KEY}",
			},
		},
		{
			// In-process transport — env refs are skipped regardless of enabled state.
			ID:        "inprocess-enabled",
			Enabled:   enabled,
			Transport: string(TransportInProcess),
			Env: map[string]string{
				"MISSING_KEY": "${MISSING_KEY}",
			},
		},
	}

	issues := ValidateEnabledMCPSourceEnvRefs(sources)
	// Only the enabled stdio source's missing env var should be reported.
	// Disabled source and in-process source are both skipped.
	require.NotEmpty(t, issues)
	for _, issue := range issues {
		require.Equal(t, "custom-enabled", issue.SourceID)
		require.Equal(t, "MISSING_KEY", issue.VarName)
	}
}

func TestValidateEnabledMCPSourceEnvRefs_UsesSourceEnv(t *testing.T) {
	enabled := typ.BoolPtr(true)
	sources := []typ.MCPSourceConfig{
		{
			ID:        "custom-enabled",
			Enabled:   enabled,
			Transport: "stdio",
			Env: map[string]string{
				"MY_KEY": "resolved-value",
			},
		},
	}

	issues := ValidateEnabledMCPSourceEnvRefs(sources)
	require.Empty(t, issues)
}
