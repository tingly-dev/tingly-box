package project

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/agentboot"
	"github.com/tingly-dev/agentboot/claude"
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

// Moved here from non-test code: only tests use these.

// ParseBtw reads a whole message "/btw <question>". ok is false for text that
// is not a btw command; question may be empty.
func ParseBtw(text string) (question string, ok bool) {
	cmd := parseCommand(text)
	return cmd.args, cmd.kind == cmdBtw
}

// StopTurn ends the project's running coordinator turn at the user's request,
// as a thread's Stop does: the message and anything the turn already produced
// stay in the conversation, the input counts as handled, and the queue moves
// on to what is behind it — no recovery is asked for.
func (c *Coordinator) StopTurn(projectID string) error {
	if !c.live() {
		return errNoSessions
	}
	main, err := c.mainOf(projectID)
	if err != nil {
		return err
	}
	if c.threads.Running(main) {
		c.threads.Stop(main, Source{})
	}
	return nil
}

// NormalizeScheduleTimezone returns the stored name for tz (UTC when empty).
func NormalizeScheduleTimezone(tz string) (string, error) {
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return "", err
	}
	return loc.String(), nil
}

// ValidateScheduleCadence refuses an expression that would run more often than
// once a minute. Standard cron cannot, but the guard keeps the promise if a
// finer syntax is added later.
func ValidateScheduleCadence(expr, tz string, after time.Time) error {
	runs, err := ScheduleNextRuns(expr, tz, after, 2)
	if err != nil {
		return err
	}
	if !ScheduleSpacingOK(runs[0], runs[1]) {
		return fmt.Errorf("schedule must not run more often than once a minute")
	}
	return nil
}

// DefaultCardActions is the action set a card gets when its payload names
// none: start or dismiss one proposal, and start or dismiss the rest.
func DefaultCardActions() []CardAction {
	return []CardAction{
		{ID: ActionStart, Style: "primary", Scope: "item"},
		{ID: ActionDismiss, Style: "default", Scope: "item"},
		{ID: ActionStartAll, Style: "primary", Scope: "card"},
		{ID: ActionDismissAll, Style: "default", Scope: "card"},
	}
}

// RegisterCardAction makes id an action services may put on a proposal card.
// It replaces an earlier handler for the same idea. A nil handler removes it.
func (c *Coordinator) RegisterCardAction(id string, h CardActionHandler) {
	c.actionsMu.Lock()
	defer c.actionsMu.Unlock()
	if c.actions == nil {
		c.actions = map[string]CardActionHandler{}
	}
	if h == nil {
		delete(c.actions, id)
		return
	}
	c.actions[id] = h
}

// IMGroup reports whether this is an IM group chat, where writes that change
// the project for everyone need a privileged sender.
func (o ToolOrigin) IMGroup() bool { return o.Kind == db.SourceIM && o.Group }

// queuedPrompt is the text a thread's turn starts with: the message, marked
// when the coordinator relayed it, plus its attachments.
func queuedPrompt(q queued, libraryDir string) string {
	text := q.text
	if q.relayed {
		text = coordinatorNote + text
	}
	return withAttachments(literalPrompt(text), libraryDir, q.atts)
}
