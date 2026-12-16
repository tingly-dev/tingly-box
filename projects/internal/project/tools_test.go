package project

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// toolsFixture is a project with a worker and a folder session, and the tool
// registry of a service that has a coordinator.
type toolsFixture struct {
	store  *db.Store
	svc    *Service
	tools  *sessionToolsMCP
	p      *db.Project
	worker *db.Thread
	folder *db.Thread
}

func newToolsFixture(t *testing.T) *toolsFixture {
	t.Helper()
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	p := mkProject(t, store, &db.Project{Name: "One"})
	worker := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Agent: db.AgentClaudeCode, Title: "W"}
	require.NoError(t, store.CreateThread(worker))
	folderProject, err := store.OpenFolder(realTempDir(t), "")
	require.NoError(t, err)
	folder := &db.Thread{ProjectID: folderProject.ID, Agent: db.AgentClaudeCode, Title: "F"}
	require.NoError(t, store.CreateThread(folder))
	svc := &Service{Store: store, Layout: Layout{Root: t.TempDir()}, Hub: NewHub()}
	svc.Coordinator = &Coordinator{store: store, layout: svc.Layout, hub: svc.Hub}
	svc.Links = NewLinks(store, newFakeGitHub(), nil)
	// Only to be offered request_permission; no test here calls it.
	svc.Threads = &Threads{store: store}
	return &toolsFixture{store: store, svc: svc, tools: &sessionToolsMCP{service: svc}, p: p, worker: worker, folder: folder}
}

func (f *toolsFixture) client(t *testing.T, threadID string) (*mcp.ClientSession, *coordinatorToolTurn) {
	t.Helper()
	return connectTools(t, f.svc, threadID, false)
}

// connectTools builds the MCP server of thread threadID's session the way
// config does, begins the coordinator's turn if it has one, and connects a
// client to it.
func connectTools(t *testing.T, svc *Service, threadID string, userTriggered bool) (*mcp.ClientSession, *coordinatorToolTurn) {
	t.Helper()
	return connectToolsFrom(t, svc, threadID, userTriggered, ToolOrigin{})
}

// connectToolsFrom is connectTools with the origin the turn came from, for
// permission and audit tests.
func connectToolsFrom(t *testing.T, svc *Service, threadID string, userTriggered bool, origin ToolOrigin) (*mcp.ClientSession, *coordinatorToolTurn) {
	t.Helper()
	srv, turn, err := (&sessionToolsMCP{service: svc}).buildFor(threadID)
	require.NoError(t, err)
	if turn != nil {
		th, err := svc.Store.GetThread(threadID)
		require.NoError(t, err)
		p, err := svc.Store.GetProject(th.ProjectID)
		require.NoError(t, err)
		turn.begin(p, userTriggered, origin)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(context.Background(), st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs, turn
}

func listTools(t *testing.T, cs *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	return res.Tools
}

func toolNames(tools []*mcp.Tool) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// This list is the boundary: a tool added to a scope has to be added here, so
// it cannot become visible to a worker or a folder session by accident.
func TestToolsOfEachScope(t *testing.T) {
	f := newToolsFixture(t)
	coordinator := []string{"close_decision", "forget", "get_thread", "list_shared_files", "list_threads", "message_thread", "no_update", "propose_threads",
		"read_conversation", "read_shared_file", "remember", "rename_thread", "request_decision", "resolve_thread",
		"schedule_create", "schedule_list", "schedule_update", "send_file", "start_thread", "stop_thread", "update_instructions"}
	// The GitHub tools are the thread's own: they act on its checkout, which the
	// coordinator does not have.
	// notify_coordinator is how a thread reaches the coordinator mid-turn.
	// request_permission is how a thread asks the user for a permission on purpose.
	thread := []string{"close", "comment", "create_issue", "create_pr", "merge", "notify_coordinator", "request_permission", "send_file", "update", "view"}
	for _, c := range []struct {
		name     string
		threadID string
		want     []string
	}{
		{"coordinator", f.p.MainThreadID, coordinator},
		{"worker", f.worker.ID, thread},
		{"folder session", f.folder.ID, thread},
	} {
		t.Run(c.name, func(t *testing.T) {
			cs, _ := f.client(t, c.threadID)
			tools := listTools(t, cs)
			assert.Equal(t, c.want, toolNames(tools))
			for _, tool := range tools {
				props := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
				assert.NotContains(t, props, "project_id", "%s: the project comes from the capability URL", tool.Name)
				if c.name != "coordinator" {
					assert.NotContains(t, props, "thread_id", "%s: a worker's tools act on itself only", tool.Name)
					if !slices.Contains(githubToolNames, tool.Name) { // the GitHub tools may name another of the project's repositories
						assert.NotContains(t, props, "repo", "%s: a thread's repository is its own, never named", tool.Name)
					}
					if tool.Name != "create_pr" && tool.Name != "merge" { // a stack's other branches: local ones of this checkout only
						assert.NotContains(t, props, "head", "%s: a thread's branch is its own, never named", tool.Name)
					}
				}
			}
		})
	}
}

// What the coordinator sees on every request. Raise the limit on purpose, not
// by accident: each tool costs tokens on every turn. (Raised to 12500 when
// start_thread gained an output schema for its seq.)
func TestCoordinatorToolListStaysSmall(t *testing.T) {
	f := newToolsFixture(t)
	cs, _ := f.client(t, f.p.MainThreadID)
	b, err := json.Marshal(listTools(t, cs))
	require.NoError(t, err)
	t.Logf("coordinator tool list: %d bytes", len(b))
	// Raised to 12500 when start_thread gained an output schema for its seq;
	// raised to 15000 when the three schedule tools (list/create/update) were
	// added at the user's request; raised to 15500 when start_thread and
	// propose_threads took cite (the user's words in a new thread's task).
	// Raise again on purpose, not by accident.
	assert.Less(t, len(b), 15500)
}

// A settings change refuses the coordinator's next tool call once; the retry
// runs against the new settings instead of being refused for the rest of the turn.
func TestSettingsChangeRefusesOnlyOnce(t *testing.T) {
	f := newToolsFixture(t)
	cs, _ := f.client(t, f.p.MainThreadID)
	call := func() *mcp.CallToolResult {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "remember", Arguments: map[string]any{"topic": "t", "content": "c", "summary": "s"}})
		require.NoError(t, err)
		return res
	}
	require.False(t, call().IsError)

	cur, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	cur.Instructions = "Changed elsewhere."
	require.NoError(t, f.store.SaveProject(cur))

	assert.True(t, call().IsError, "the call straddling the change is refused")
	assert.False(t, call().IsError, "the retry uses the current settings")
	assert.False(t, call().IsError)
}

// githubToolNames are the tools that take repo (links_repo.go).
var githubToolNames = []string{toolCreateIssue, toolCreatePR, toolUpdate, toolComment, toolMerge, toolClose, toolView}
