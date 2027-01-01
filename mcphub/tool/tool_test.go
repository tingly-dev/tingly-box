package tool

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func connect(t *testing.T, srv *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(context.Background(), st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func text(res *mcp.CallToolResult) string {
	return res.Content[0].(*mcp.TextContent).Text
}

func TestRegisterValidatesInputAndTurnsErrorsIntoResults(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	_, err := Register(srv, Definition{
		Name: "echo", Description: "d", ReadOnly: true, Strict: true,
		Properties: map[string]any{"msg": StrProp("m")}, Required: []string{"msg"},
		Handle: Typed(func(_ context.Context, in struct{ Msg string }) (string, error) {
			if in.Msg == "boom" {
				return "", assert.AnError
			}
			return in.Msg, nil
		}),
	})
	require.NoError(t, err)
	cs := connect(t, srv)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"msg": "hi"}})
	require.NoError(t, err)
	assert.Equal(t, "hi", text(res))

	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Contains(t, text(res), "invalid input")

	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"msg": "hi", "extra": 1}})
	require.NoError(t, err)
	assert.True(t, res.IsError, "strict refuses an unlisted property")

	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"msg": "boom"}})
	require.NoError(t, err)
	assert.True(t, res.IsError)

	list, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, list.Tools, 1)
	require.NotNil(t, list.Tools[0].Annotations)
	assert.True(t, list.Tools[0].Annotations.ReadOnlyHint)
}

func TestRegisterRefusesAToolWithoutAHandler(t *testing.T) {
	_, err := Register(mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil), Definition{Name: "x"})
	assert.Error(t, err)
}
