package project

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// mkProject stores p as a project with its main thread.
func mkProject(t *testing.T, store *db.Store, p *db.Project) *db.Project {
	t.Helper()
	if p.GitHubAuto == nil {
		// The tests from before the GitHub settings: the tools did these on
		// their own then (merge asked through a rule outside the tools).
		p.GitHubAuto = []string{links.GitHubPublish, links.GitHubRewrite, links.GitHubMerge}
	}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{Origin: "user"}, ""))
	return p
}

// realTempDir is t.TempDir with its symlinks resolved, the way a folder is
// stored (on macOS /var is a link to /private/var).
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// mainThread is the id of a project's main thread.
func mainThread(t *testing.T, store *db.Store, projectID string) string {
	t.Helper()
	p, err := store.GetProject(projectID)
	require.NoError(t, err)
	return p.MainThreadID
}

// convo is a project's conversation: its main thread's events.
func convo(t *testing.T, store *db.Store, projectID string) []db.ThreadEvent {
	t.Helper()
	evs, err := store.ListThreadEvents(mainThread(t, store, projectID))
	require.NoError(t, err)
	return evs
}

// startFolder opens the folder as a project and starts a thread in it.
func (f *testFixture) startFolder(folder string, spec FolderThreadSpec) (*db.Thread, error) {
	path, err := CleanFolder(folder)
	if err != nil {
		return nil, err
	}
	p, err := f.store.OpenFolder(path, "")
	if err != nil {
		return nil, err
	}
	spec.ProjectID = p.ID
	return f.threads.StartFolderThread(spec)
}

// shutdownAndSettle stops every turn and waits for the threads' bookkeeping
// to finish, so no goroutine is still writing into a test's temp dir (events,
// git stats, worktree files) when t.TempDir's cleanup removes it.
func shutdownAndSettle(th *Threads) {
	th.Shutdown(context.Background())
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		th.mu.Lock()
		idle := len(th.active) == 0
		th.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// settleCoordinator waits for the coordinator's running turns to finish, for
// the same reason. Register it after the coordinator is made: cleanups run in
// reverse, so it runs before the threads shut down.
func settleCoordinator(c *Coordinator) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c.threads.coordinatorsIdle() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// occupyCoordinator makes the loop read a coordinator turn as running, so
// inputs posted meanwhile wait behind it; freeCoordinator ends that.
func occupyCoordinator(svc *Service, mainThreadID string) {
	svc.Threads.mu.Lock()
	svc.Threads.active[mainThreadID] = &activeThread{current: &queued{}}
	svc.Threads.mu.Unlock()
}

func freeCoordinator(svc *Service, mainThreadID string) {
	svc.Threads.mu.Lock()
	delete(svc.Threads.active, mainThreadID)
	svc.Threads.mu.Unlock()
}

// permissionsOf is the permissions object of a parsed Claude settings file.
func permissionsOf(doc map[string]any) map[string]any {
	perms, _ := doc["permissions"].(map[string]any)
	if perms == nil {
		return map[string]any{}
	}
	return perms
}

// rulePath is an absolute path in Claude's permission-rule syntax.
func rulePath(p string) string {
	if strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

// renderedPerms renders c as the production Claude agent would and returns
// its permissions object.
func renderedPerms(t *testing.T, c agentboot.SessionConfig) map[string]any {
	t.Helper()
	b, err := renderEngine().RenderSessionConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return permissionsOf(doc)
}

// claudeDisallowed is the --disallowedTools list Claude Code gets for opts.
func claudeDisallowed(t *testing.T, opts agentboot.ExecutionOptions) []string {
	t.Helper()
	d := claude.NewDriver(claude.Config{})
	d.SetCLIPath("/bin/true")
	d.SetForceAvailable(true)
	spec, err := d.Prepare(context.Background(), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range spec.Command {
		if a == "--disallowedTools" && i+1 < len(spec.Command) {
			return strings.Split(spec.Command[i+1], ",")
		}
	}
	return nil
}
