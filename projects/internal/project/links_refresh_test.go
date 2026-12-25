package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// openedPR gives the worker an open PR of its own, read just now.
func (f *linksFixture) openedPR(t *testing.T) *db.ThreadLink {
	t.Helper()
	it := f.gh.add(db.LinkPR, "Add a", func(it *github.Item) { it.CI, it.MergeState = "pending", "unknown" })
	l, err := f.links.Record(f.thread(t), github.Repo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, it)
	require.NoError(t, err)
	f.events = nil
	return l
}

func (f *linksFixture) reads() int {
	n := 0
	for _, c := range f.gh.called() {
		if strings.HasPrefix(c, "read ") {
			n++
		}
	}
	return n
}

func (f *linksFixture) link(t *testing.T, n int) *db.ThreadLink {
	t.Helper()
	l, err := f.store.FindThreadLink(f.worker.ID, "acme/widgets", n)
	require.NoError(t, err)
	return l
}

func TestSweepReadsOpenItemsOnSchedule(t *testing.T) {
	f := newLinksFixture(t)
	l := f.openedPR(t)
	ctx := context.Background()

	f.links.Sweep(ctx)
	assert.Equal(t, 0, f.reads(), "just read: not due")

	f.advance(links.LinkInterval - links.LinkSweepEvery/4 - time.Second)
	f.links.Sweep(ctx)
	assert.Equal(t, 0, f.reads(), "not yet due")

	// A tick that lands a few seconds before the exact interval still counts.
	f.advance(2 * time.Second)
	f.gh.set(l.Number, func(it *github.Item) { it.CI, it.MergeState = "passing", "ready" })
	f.links.Sweep(ctx)
	assert.Equal(t, 1, f.reads())
	got := f.link(t, l.Number)
	assert.Equal(t, "passing", got.CI)
	assert.Equal(t, "ready", got.MergeState)
	assert.Equal(t, []string{f.worker.ID}, f.events, "a changed reading is published")

	// An unchanged reading moves the clock and publishes nothing.
	f.events = nil
	f.advance(links.LinkInterval)
	f.links.Sweep(ctx)
	assert.Equal(t, 2, f.reads())
	assert.Empty(t, f.events)
	assert.Equal(t, f.clock.Unix(), f.link(t, l.Number).RefreshedAt.Unix())
}

func TestSweepNeverReadsAFinishedItemAgain(t *testing.T) {
	f := newLinksFixture(t)
	l := f.openedPR(t)
	f.gh.set(l.Number, func(it *github.Item) { it.State = "merged" })
	f.advance(links.LinkInterval)
	f.links.Sweep(context.Background())
	require.Equal(t, 1, f.reads())
	assert.Equal(t, db.LinkStateMerged, f.link(t, l.Number).State)

	f.advance(24 * time.Hour)
	f.links.Sweep(context.Background())
	assert.Equal(t, 1, f.reads(), "merged is final")
}

func TestSweepBacksOffAfterFailuresAndKeepsTheLastReading(t *testing.T) {
	f := newLinksFixture(t)
	l := f.openedPR(t)
	ctx := context.Background()
	f.gh.set(l.Number, func(it *github.Item) { it.CI = "failing" })
	f.gh.fail = errors.New("HTTP 502 bad gateway")

	// The waits double: 5, 10, 20, 40, 60 (the cap), 60 minutes.
	for i, want := range []time.Duration{5, 10, 20, 40, 60, 60} {
		wait := want * time.Minute
		f.advance(wait - links.LinkSweepEvery/4 - 2*time.Second)
		before := f.reads()
		f.links.Sweep(ctx)
		require.Equal(t, before, f.reads(), "step %d: not read before %s", i, wait)
		f.advance(3 * time.Second)
		f.links.Sweep(ctx)
		require.Equal(t, before+1, f.reads(), "step %d: read once when due", i)
		got := f.link(t, l.Number)
		assert.Equal(t, i+1, got.Failures)
		assert.Contains(t, got.LastError, "bad gateway")
		assert.Equal(t, "pending", got.CI, "the last good reading stays")
	}
}

func TestOneSuccessClearsTheBackoff(t *testing.T) {
	f := newLinksFixture(t)
	l := f.openedPR(t)
	ctx := context.Background()
	f.gh.fail = errors.New("boom")
	f.advance(links.LinkInterval)
	f.links.Sweep(ctx)
	require.Equal(t, 1, f.link(t, l.Number).Failures)
	assert.Equal(t, []string{f.worker.ID}, f.events, "the first failure is shown")

	f.gh.fail = nil
	f.gh.set(l.Number, func(it *github.Item) { it.CI = "passing" })
	f.advance(2 * links.LinkInterval)
	f.links.Sweep(ctx)
	got := f.link(t, l.Number)
	assert.Equal(t, 0, got.Failures)
	assert.Empty(t, got.LastError)
	assert.Equal(t, "passing", got.CI)
}

func TestSweepIsBoundedAndSkipsArchivedProjects(t *testing.T) {
	f := newLinksFixture(t)
	for i := 0; i < links.LinkSweepMax+5; i++ {
		f.openedPR(t)
	}
	f.advance(links.LinkInterval)
	f.links.Sweep(context.Background())
	assert.Equal(t, links.LinkSweepMax, f.reads(), "one sweep reads at most the cap")
	f.links.Sweep(context.Background())
	assert.Equal(t, links.LinkSweepMax+5, f.reads(), "the rest follow on the next sweep, the ones just read are not due")

	p, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	now := time.Now()
	p.ArchivedAt = &now
	require.NoError(t, f.store.SaveProject(p))
	f.advance(24 * time.Hour)
	f.links.Sweep(context.Background())
	assert.Equal(t, links.LinkSweepMax+5, f.reads(), "an archived project is left alone")
}

func TestThreadsCarryTheirLinks(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := &db.Thread{ProjectID: f.project.ID, Agent: db.AgentClaudeCode, Title: "W"}
	require.NoError(t, f.store.CreateThread(th))
	_, err := f.store.UpsertThreadLink(th.ID, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 5, State: db.LinkStateOpen, CI: "failing"})
	require.NoError(t, err)
	// The links ride on the thread row: every way a thread is read has them.
	got, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	require.Len(t, got.Links, 1)
	assert.Equal(t, 5, got.Links[0].Number)
	assert.Equal(t, " prs=#5(open checks=failing)", linksNote(got.Links))
	listed, err := f.store.ListThreads(f.project.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Len(t, listed[0].Links, 1)
}

func TestGetThreadShowsLinksToTheCoordinator(t *testing.T) {
	f := newLinksFixture(t)
	l := f.openedPR(t)
	f.gh.set(l.Number, func(it *github.Item) { it.CI, it.MergeState = "failing", "conflicts" })
	f.advance(links.LinkInterval)
	f.links.Sweep(context.Background())

	f.svc.Coordinator.threads = &Threads{store: f.store, backgroundList: func(string) []engine.TaskBrief { return nil }}
	cs, _ := f.client(t, f.p.MainThreadID)
	out, isErr := f.call(t, cs, "get_thread", map[string]any{"thread_id": f.worker.ID[:8]})
	require.False(t, isErr, out)
	assert.Contains(t, out, "issues and PRs")
	assert.Contains(t, out, "checks=failing")
	assert.Contains(t, out, "merge=conflicts")
	assert.Contains(t, out, " ago")
	list, _ := f.call(t, cs, "list_threads", map[string]any{})
	assert.Contains(t, list, "prs=#")
}

// No Projects tool asks through a permission rule: the GitHub tools ask on
// their own card from the project's settings (links.Service.gate). Only the native
// SendMessage asks, which the approval prompt answers (native_channel.go).
func TestBuiltinToolPermissionRules(t *testing.T) {
	m := &Threads{layout: Layout{Root: t.TempDir()}, engine: renderEngine()}
	for _, auto := range [][]string{nil, {}, links.GitHubGroups} {
		c := m.threadConfig(&db.Project{ID: "p", GitHubAuto: auto}, &db.Thread{ID: "t", ProjectID: "p"}, "")
		perms := renderedPerms(t, agentboot.SessionConfig{Isolated: c.Isolated, HostTools: c.HostTools})
		assert.Equal(t, []any{"mcp__tingly-projects"}, perms["allow"], "the whole server, tools added later included: %v", auto)
		assert.Equal(t, []any{toolSendMessage}, perms["ask"], "no ask rule for a GitHub tool: %v", auto)
	}

	// The Bash commands keep asking whatever the project says.
	_, ask := autoGitRules(&db.Project{GitHubAuto: links.GitHubGroups, ThreadPermissionMode: "auto"}, &db.Thread{Branch: "tp/x", BaseBranch: "main"})
	assert.Contains(t, ask, "Bash(gh pr create *)")
	assert.Contains(t, ask, "Bash(gh pr merge *)")
}

func TestThreadSettingsFileAllowsTheProjectsTools(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	th := &db.Thread{ID: "t1", ProjectID: p.ID}
	require.NoError(t, f.threads.writeSettings(p, th))
	b, err := os.ReadFile(f.threads.layout.SettingsFile(p.ID, th.ID))
	require.NoError(t, err)
	assert.Contains(t, string(b), `"mcp__tingly-projects"`, "an existing project (nothing saved) is allowed too")
}

// A Projects tool that still reaches the approval prompt (a rule from a profile
// that asks) is approved there: the GitHub tools ask on their own card.
func TestProjectsToolsAreApprovedAtThePrompt(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := &db.Thread{ProjectID: f.project.ID, Agent: db.AgentClaudeCode, Title: "W"}
	require.NoError(t, f.store.CreateThread(th))
	for _, tool := range []string{"mcp__tingly-projects__create_pr", "mcp__tingly-projects__merge", "mcp__tingly-projects__close", "mcp__tingly-projects__send_file"} {
		assert.True(t, f.threads.builtinToolAllowed(th.ID, tool), tool)
	}
	for _, tool := range []string{"mcp__other__create_pr", "Bash"} {
		assert.False(t, f.threads.builtinToolAllowed(th.ID, tool), tool)
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"token ghp_abcdefghijklmnopqrstuvwxyz0123456789 end": "token [redacted] end",
		"github_pat_11ABCDEFG0abcdefghijklmnopqrstuvwxyz":    "[redacted]",
		"Authorization: Bearer abc.def-ghi":                  "Authorization: Bearer [redacted]",
		"GH_TOKEN=abc123 gh":                                 "GH_TOKEN=[redacted] gh",
		"fatal: https://user:p4ss@github.com/a/b.git":        "fatal: https://github.com/a/b.git",
		"https://x-access-token:ghs_abc@github.com/a/b":      "https://github.com/a/b",
		"nothing secret here":                                "nothing secret here",
	} {
		assert.Equal(t, want, github.Redact(in), in)
	}
}

// fakeGH writes a gh executable that records its arguments and body and
// answers from a canned file, so github.CLI is exercised with no network.
func fakeGH(t *testing.T, answer string, exit int) (bin, logFile string) {
	t.Helper()
	dir := t.TempDir()
	logFile = filepath.Join(dir, "log")
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> " + logFile + "\n" +
		"cat >> " + logFile + "\n" +
		"if [ " + string(rune('0'+exit)) + " -ne 0 ]; then echo 'gh: HTTP 422 Unprocessable ghp_abcdefghijklmnopqrstuvwxyz0123456789' >&2; exit " + string(rune('0'+exit)) + "; fi\n" +
		"cat <<'EOF'\n" + answer + "\nEOF\n"
	bin = filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
	return bin, logFile
}

func TestGhCLIUsesRESTWithAJSONBody(t *testing.T) {
	bin, logFile := fakeGH(t, `{"number":7,"html_url":"https://github.com/acme/widgets/pull/7","title":"T","state":"open","head":{"ref":"tp/x","sha":"abc"},"base":{"ref":"main"},"mergeable_state":"dirty"}`, 0)
	g := github.CLI{Bin: bin}
	repo := github.Repo{Owner: "acme", Name: "widgets"}

	title, body := "New \"title\"", "line 1\nline 2 $(rm -rf /) `x`"
	it, err := g.UpdatePR(context.Background(), repo, 7, &title, &body, nil)
	require.NoError(t, err)
	assert.Equal(t, 7, it.Number)
	assert.Equal(t, "conflicts", it.MergeState)
	b, err := os.ReadFile(logFile)
	require.NoError(t, err)
	got := string(b)
	assert.Contains(t, got, "api -X PATCH --input - repos/acme/widgets/pulls/7", "REST, not `gh pr edit`")
	assert.Contains(t, got, `"title":"New \"title\""`)
	assert.Contains(t, got, `$(rm -rf /)`, "the body travels as data, never through a shell")
	assert.NotContains(t, got, `"base"`, "an unset field is not sent")

	// An issue is edited through the issues endpoint, with only the fields given.
	_, err = g.UpdateIssue(context.Background(), repo, 9, &title, nil)
	require.NoError(t, err)
	b, _ = os.ReadFile(logFile)
	assert.Contains(t, string(b), "api -X PATCH --input - repos/acme/widgets/issues/9")

	_, err = g.CreatePR(context.Background(), repo, "T", "B", "tp/x", "main", true)
	require.NoError(t, err)
	b, _ = os.ReadFile(logFile)
	assert.Contains(t, string(b), "api -X POST --input - repos/acme/widgets/pulls")
	assert.Contains(t, string(b), `"draft":true`)
}

func TestGhCLIErrorsAreRedactedAndGhMissingIsSaid(t *testing.T) {
	bin, _ := fakeGH(t, "", 1)
	_, err := github.CLI{Bin: bin}.CreateIssue(context.Background(), github.Repo{Owner: "a", Name: "b"}, "t", "b")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 422")
	assert.NotContains(t, err.Error(), "ghp_abcdef")

	_, err = github.CLI{Bin: filepath.Join(t.TempDir(), "no-gh")}.DefaultBranch(context.Background(), github.Repo{Owner: "a", Name: "b"})
	assert.ErrorIs(t, err, github.ErrUnavailable)
}

// A folder session is offered the Projects tools like a project thread, and its
// settings file is a different one (it has no project settings of its own).
func TestFolderSessionSettingsCarryTheGitHubRules(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	m := &Threads{layout: Layout{Root: t.TempDir()}, engine: renderEngine()}
	folder := t.TempDir()
	p, err := store.OpenFolder(folder, "")
	require.NoError(t, err)
	th := &db.Thread{ProjectID: p.ID, Cwd: folder, Title: "S"}
	require.NoError(t, store.CreateThread(th))

	path, err := m.sessionSettings(p, th, "")
	require.NoError(t, err)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"mcp__tingly-projects"`, "the Projects tools are allowed")
}
