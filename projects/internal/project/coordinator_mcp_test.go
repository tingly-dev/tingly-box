package project

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestCoordinatorMCPValidatesAndScopesTools(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	p := mkProject(t, store, &db.Project{Name: "One"})
	other := mkProject(t, store, &db.Project{Name: "Other"})
	svc := &Service{Store: store, Layout: Layout{Root: t.TempDir()}, Hub: NewHub()}
	coord := &Coordinator{store: store, layout: svc.Layout, hub: svc.Hub}
	svc.Coordinator = coord
	cs, _ := connectTools(t, svc, p.MainThreadID, true)
	listed, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, len(coord.coordinatorTools())+1, "coordinator tools (the two shared-file readers among them) and send_file")
	call := func(name string, args any) *mcp.CallToolResult {
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err)
		return result
	}
	require.True(t, call("start_thread", map[string]any{"task": "missing title"}).IsError)
	require.True(t, call("no_update", map[string]any{}).IsError)
	require.True(t, call("get_thread", map[string]any{"thread_id": other.MainThreadID}).IsError)
	require.False(t, call("list_threads", map[string]any{}).IsError)
	changed, err := store.GetProject(p.ID)
	require.NoError(t, err)
	changed.Goal = "changed"
	require.NoError(t, store.SaveProject(changed))
	require.True(t, call("list_threads", map[string]any{}).IsError)
}

// structuredInt reads an integer out of structured content whichever numeric
// type the MCP client's JSON decoder produced: go-sdk v1.9 decodes structured
// content numbers as json.Number to preserve precision, where older versions
// used float64.
func structuredInt(t *testing.T, structured map[string]any, key string) int64 {
	t.Helper()
	switch v := structured[key].(type) {
	case json.Number:
		n, err := v.Int64()
		require.NoError(t, err, "structured %s is an integer", key)
		return n
	case float64:
		require.Equal(t, v, math.Trunc(v), "structured %s is an integer", key)
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		t.Fatalf("structured %s has type %T, want a number", key, structured[key])
		return 0
	}
}

// TestStartThreadReturnsSeq checks that start_thread answers with the number the
// database just assigned, both in its text (#N) and as structured content (seq),
// so a client need not list threads or parse the sentence.
func TestStartThreadReturnsSeq(t *testing.T) {
	ctx := context.Background()
	f, svc := newServiceFixture(t, testHost{}, func(turn *enginetest.Turn) error {
		turn.Say("ok", 1, 1)
		return nil
	}, nil)
	cs, _ := connectTools(t, svc, f.project.MainThreadID, false)

	start := func(title string) (map[string]any, string) {
		t.Helper()
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "start_thread", Arguments: map[string]any{
			"title": title, "task": "do " + title, "repo": "none",
		}})
		require.NoError(t, err)
		require.False(t, result.IsError, "start_thread: %v", result.Content)
		structured, ok := result.StructuredContent.(map[string]any)
		require.True(t, ok, "start_thread answers with structured content")
		text, ok := result.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		return structured, text.Text
	}

	first, firstText := start("First")
	firstID, ok := first["thread_id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, firstID)
	// The returned number is the row's own number, and the text names that thread.
	th, err := f.store.GetThread(firstID)
	require.NoError(t, err)
	require.Positive(t, th.Seq)
	require.Equal(t, int64(th.Seq), structuredInt(t, first, "seq"), "structured seq is the DB's number")
	require.Contains(t, firstText, fmt.Sprintf("#%d ", th.Seq))
	require.Contains(t, firstText, th.ID[:8])

	// The next start gets the next number, never the same one.
	second, _ := start("Second")
	secondID, _ := second["thread_id"].(string)
	th2, err := f.store.GetThread(secondID)
	require.NoError(t, err)
	require.Equal(t, th.Seq+1, th2.Seq)
	require.Equal(t, int64(th2.Seq), structuredInt(t, second, "seq"))

	// A main thread is #0 and never takes a number.
	main, err := f.store.GetThread(f.project.MainThreadID)
	require.NoError(t, err)
	require.Zero(t, main.Seq)
}
