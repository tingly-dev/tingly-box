package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

type fakeInProcess struct {
	timeout  time.Duration
	deadline time.Duration
}

func (f *fakeInProcess) ListTools(context.Context) ([]ToolDefinition, error) {
	schema, _ := json.Marshal(map[string]any{"type": "object"})
	return []ToolDefinition{{Name: "ping", Description: "ping", InputSchema: schema}}, nil
}

func (f *fakeInProcess) CallTool(ctx context.Context, name, args string) (coretool.ToolResult, error) {
	if dl, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(dl)
	}
	return coretool.TextToolResult("pong " + args), nil
}

func (f *fakeInProcess) CallTimeout() time.Duration { return f.timeout }

func TestInProcessSource(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{RequestTimeout: 30, Sources: []typ.MCPSourceConfig{{
		ID: mcptools.BuiltinImagesSourceID, Origin: "builtin", Transport: mcptools.TransportInProcess, Enabled: typ.BoolPtr(true),
	}}}
	rt := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	require.NotNil(t, rt)
	t.Cleanup(rt.Close)
	ctx := context.Background()

	// Before registration the source reports unconfigured, not an error.
	status, err := rt.DiscoverSource(ctx, mcptools.BuiltinImagesSourceID)
	require.NoError(t, err)
	assert.Equal(t, "unconfigured", status.State)

	fake := &fakeInProcess{timeout: 5 * time.Minute}
	rt.RegisterInProcessSource(mcptools.BuiltinImagesSourceID, fake)

	tools, err := rt.ListClientSourceToolsForMCP(ctx)
	require.NoError(t, err)
	require.Len(t, tools[mcptools.BuiltinImagesSourceID], 1, "an in-process source is an ordinary client source")
	assert.Equal(t, "ping", tools[mcptools.BuiltinImagesSourceID][0].Name)
	assert.Empty(t, rt.ListServerToolsForInjection(ctx), "and is never injected into model requests")

	res, err := rt.CallTool(ctx, NormalizeToolName(mcptools.BuiltinImagesSourceID, "ping"), `{"x":1}`)
	require.NoError(t, err)
	assert.Equal(t, `pong {"x":1}`, res.FirstText())
	assert.Greater(t, fake.deadline, time.Minute, "the source's own timeout replaces the 30 s shared one")

	cfg.Sources[0].ToolPolicies = map[string]typ.MCPToolPolicy{"ping": {Enabled: typ.BoolPtr(false)}}
	_, err = rt.CallTool(ctx, NormalizeToolName(mcptools.BuiltinImagesSourceID, "ping"), `{}`)
	assert.Error(t, err, "per-tool switches apply")
}

func TestInProcessTransportReservedInEnvRefs(t *testing.T) {
	issues := ValidateEnabledMCPSourceEnvRefs([]typ.MCPSourceConfig{{ID: "images", Transport: mcptools.TransportInProcess, Env: map[string]string{"X": "${MISSING_VAR_FOR_TEST}"}}})
	assert.Empty(t, issues)
}

func TestRegisterBuiltinImagesKeepsUserChoices(t *testing.T) {
	seeded := registerBuiltinImages(nil)
	require.Len(t, seeded, 1)
	assert.False(t, typ.IsMCPSourceEnabled(seeded[0]))
	assert.Equal(t, mcptools.TransportInProcess, seeded[0].Transport)

	seeded[0].Enabled = typ.BoolPtr(true)
	seeded[0].ToolPolicies = map[string]typ.MCPToolPolicy{mcptools.ImageEditToolName: {Enabled: typ.BoolPtr(false)}}
	seeded[0].Transport = "stdio"
	again := registerBuiltinImages(seeded)
	require.Len(t, again, 1)
	assert.True(t, typ.IsMCPSourceEnabled(again[0]))
	assert.False(t, *again[0].ToolPolicies[mcptools.ImageEditToolName].Enabled)
	assert.Equal(t, mcptools.TransportInProcess, again[0].Transport, "wiring is repaired")
}
