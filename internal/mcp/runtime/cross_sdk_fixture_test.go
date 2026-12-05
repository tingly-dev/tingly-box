package runtime

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// mcpGoRemote starts a real mcp-go streamable-HTTP server. The other client
// tests pair TB's go-sdk client with go-sdk server fixtures, so the client is
// only ever exercised against itself; this fixture is from the library TB uses
// to serve, so the go-sdk client is checked against a peer from the other SDK.
func mcpGoRemote(t *testing.T, label string) *httptest.Server {
	t.Helper()
	s := mcpserver.NewMCPServer("mcp-go-fixture", "1.0.0", mcpserver.WithToolCapabilities(true))
	s.AddTool(mcpgo.Tool{
		Name:           "echo",
		Description:    label,
		RawInputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
	}, func(_ context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		args, _ := req.Params.Arguments.(map[string]any)
		q, _ := args["q"].(string)
		return &mcpgo.CallToolResult{
			Content:           []mcpgo.Content{mcpgo.TextContent{Type: "text", Text: label + ":" + q}},
			StructuredContent: map[string]any{"label": label},
		}, nil
	})
	ts := httptest.NewServer(mcpserver.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

// TestGoSDKClientConsumesMCPGoServer checks the cross-SDK consume path: the
// go-sdk client lists and calls a tool on an mcp-go server and keeps the
// structured result. The fixtures the other tests use are all go-sdk servers,
// so without this the client is only verified against its own SDK.
func TestGoSDKClientConsumesMCPGoServer(t *testing.T) {
	remote := mcpGoRemote(t, "mcpgo")
	cfg := &typ.MCPRuntimeConfig{RequestTimeout: 3, Sources: []typ.MCPSourceConfig{{ID: "mcpgo", Transport: "http", Endpoint: remote.URL}}}
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	defer r.Close()

	ctx := context.Background()
	status, err := r.DiscoverSource(ctx, "mcpgo")
	require.NoError(t, err)
	require.Equal(t, "connected", status.State)
	require.Len(t, status.Tools, 1)
	require.Equal(t, "echo", status.Tools[0].Name)

	result, err := r.CallTool(ctx, status.Tools[0].NormalizedName, `{"q":"hi"}`)
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Equal(t, "mcpgo:hi", result.FirstText())
	require.Equal(t, map[string]any{"label": "mcpgo"}, result.StructuredContent)
}
