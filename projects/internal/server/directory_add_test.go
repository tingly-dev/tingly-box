package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// gitCounter puts a git on PATH that logs every call before running the real
// one, so a test can count what a request made git do. A call in a directory
// whose path holds "/slow" first sleeps slow seconds, like a disk that
// answers late.
func gitCounter(t *testing.T, slow ...int) func() []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git shim is a shell script")
	}
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "git.log")
	delay := ""
	if len(slow) > 0 {
		delay = fmt.Sprintf("case \"$*\" in *\\/slow*) sleep %d;; esac\n", slow[0])
	}
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> %q\n%sexec %q \"$@\"\n", log, delay, real)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		b, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "_"))
	}
}

// seedDirectories makes n directories a project might hold: two Git
// repositories (worktree mode) for every plain folder (shared mode).
// files > 0 fills each repository with that many committed files, so `git
// status` has a real index to check.
func seedDirectories(t testing.TB, n, files int) []map[string]string {
	t.Helper()
	root := t.TempDir()
	dirs := make([]map[string]string, 0, n)
	for i := range n {
		dir := filepath.Join(root, "d"+strconv.Itoa(i))
		require.NoError(t, os.MkdirAll(dir, 0o755))
		if i%3 == 2 {
			dirs = append(dirs, map[string]string{"path": dir, "workspace_mode": db.WorkspaceShared})
			continue
		}
		for f := range files {
			sub := filepath.Join(dir, "pkg"+strconv.Itoa(f%50))
			require.NoError(t, os.MkdirAll(sub, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(sub, strconv.Itoa(f)+".txt"), []byte(strconv.Itoa(f)), 0o644))
		}
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
			out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
			require.NoError(t, err, string(out))
		}
		dirs = append(dirs, map[string]string{"path": dir, "workspace_mode": db.WorkspaceWorktree})
	}
	return dirs
}

// addDirectory is what the settings dialog sends to add one directory: the
// whole list, with the new one last.
func addDirectory(t *testing.T, c client, id string, dirs []map[string]string, extra map[string]string) (time.Duration, db.Project) {
	t.Helper()
	var p db.Project
	start := time.Now()
	status := c.do("PATCH", "/projects/"+id, map[string]any{"directories": append(dirs, extra), "primary_repo_path": dirs[0]["path"]}, &p)
	took := time.Since(start)
	require.Equal(t, 200, status)
	return took, p
}

// Adding a directory costs the same however many the project already has:
// only the new directory is inspected, the configured ones are kept as saved.
func TestAddDirectoryProbesOnlyTheNewOne(t *testing.T) {
	calls := gitCounter(t)
	_, c := newServer(t, nil)
	var counts []int
	for _, n := range []int{5, 40} {
		dirs := seedDirectories(t, n, 0)
		var p db.Project
		require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Many", "directories": dirs}, &p))
		require.Len(t, p.Repos, n)
		extra := seedDirectories(t, 1, 0)[0]
		calls()
		_, got := addDirectory(t, c, p.ID, dirs, extra)
		counts = append(counts, len(calls()))
		require.Len(t, got.Repos, n+1)
		require.Equal(t, extra["path"], got.Repos[n].Path)
		require.Equal(t, db.WorkspaceWorktree, got.Repos[n].WorkspaceMode)
		require.Equal(t, "main", got.Repos[n].BaseBranch)
		for i, r := range got.Repos[:n] {
			require.Equal(t, p.Repos[i], r, "a configured directory is kept as saved")
		}
	}
	require.Equal(t, counts[0], counts[1], "git calls to add one directory must not grow with the directories already configured")
	require.LessOrEqual(t, counts[1], 3, "one directory takes at most three git calls")
}

// A configured directory that has gone away (an unmounted disk, a deleted
// clone) does not block adding another: threads report it when they start.
func TestAddDirectoryNextToAMissingOne(t *testing.T) {
	_, c := newServer(t, nil)
	dirs := seedDirectories(t, 3, 0)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Gone", "directories": dirs}, &p))
	require.NoError(t, os.RemoveAll(dirs[1]["path"]))
	_, got := addDirectory(t, c, p.ID, dirs, seedDirectories(t, 1, 0)[0])
	require.Len(t, got.Repos, 4)
}

// Changing a configured directory's mode still checks it: a plain folder
// cannot become a worktree directory.
func TestChangingAModeStillChecksTheDirectory(t *testing.T) {
	_, c := newServer(t, nil)
	dirs := seedDirectories(t, 3, 0)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Modes", "directories": dirs}, &p))
	changed := append([]map[string]string(nil), dirs...)
	changed[2] = map[string]string{"path": dirs[2]["path"], "workspace_mode": db.WorkspaceWorktree}
	require.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"directories": changed}, nil))
}

// Inspecting an added directory happens outside the lock every project's
// settings share: a directory on a slow disk delays only its own save.
func TestSlowDirectoryDoesNotHoldOtherProjects(t *testing.T) {
	gitCounter(t, 2)
	_, c := newServer(t, nil)
	dirs := seedDirectories(t, 1, 0)
	var a, b db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "A", "directories": dirs}, &a))
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "B", "directories": dirs}, &b))
	slow := filepath.Join(t.TempDir(), "slow")
	require.NoError(t, os.MkdirAll(slow, 0o755))
	done := make(chan int)
	go func() {
		done <- c.do("PATCH", "/projects/"+a.ID, map[string]any{"directories": append(dirs, map[string]string{"path": slow})}, nil)
	}()
	time.Sleep(300 * time.Millisecond) // A is inspecting the slow directory
	start := time.Now()
	require.Equal(t, 200, c.do("PATCH", "/projects/"+b.ID, map[string]any{"name": "B2"}, nil))
	require.Less(t, time.Since(start), time.Second, "another project's save waited on A's directory")
	require.Equal(t, 200, <-done)
}

// TestAddDirectoryTiming prints how long adding one directory takes next to
// 20, 50 and 100 configured ones, the CPU it costs (server and git) and how
// many git calls it makes. It seeds
// real repositories, so it runs only with DIRECTORY_ADD_TIMING=<files per repo>.
func TestAddDirectoryTiming(t *testing.T) {
	files, _ := strconv.Atoi(os.Getenv("DIRECTORY_ADD_TIMING"))
	if os.Getenv("DIRECTORY_ADD_TIMING") == "" {
		t.Skip("set DIRECTORY_ADD_TIMING=<files per repo> to measure")
	}
	calls := gitCounter(t)
	_, c := newServer(t, nil)
	pool := seedDirectories(t, 100, files)
	for _, n := range []int{20, 50, 100} {
		dirs := pool[:n]
		var p db.Project
		require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Timing", "directories": dirs}, &p))
		extras := []map[string]string{seedDirectories(t, 1, files)[0], seedDirectories(t, 1, files)[0], seedDirectories(t, 1, files)[0]}
		var best time.Duration
		var git int
		var cpu time.Duration
		var bytes int
		for i, extra := range extras {
			// Back to the n directories, then add a directory never seen.
			require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"directories": dirs}, nil))
			calls()
			before := cpuTime()
			took, got := addDirectory(t, c, p.ID, dirs, extra)
			cpu += cpuTime() - before
			sent, _ := json.Marshal(map[string]any{"directories": append(dirs, extra), "primary_repo_path": dirs[0]["path"]})
			back, _ := json.Marshal(got)
			bytes = len(sent) + len(back)
			git += len(calls())
			if i == 0 || took < best {
				best = took
			}
		}
		t.Logf("dirs=%d files/repo=%d add=%v cpu/add=%v git calls/add=%d bytes/add≈%d", n, files, best, cpu/time.Duration(len(extras)), git/len(extras), bytes)
	}
}

// An added Git directory keeps its remote's web page, credentials stripped,
// read with the add's three git calls; the inspect endpoint shows it before
// the save.
func TestAddedDirectoryKeepsItsRemotePage(t *testing.T) {
	_, c := newServer(t, nil)
	dirs := seedDirectories(t, 2, 0)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Remote", "directories": dirs}, &p))
	extra := seedDirectories(t, 1, 0)[0]
	out, err := exec.Command("git", "-C", extra["path"], "remote", "add", "origin", "https://x-access-token:ghp_SECRET@github.com/org/repo.git").CombinedOutput()
	require.NoError(t, err, string(out))

	var inspected map[string]any
	require.Equal(t, 200, c.do("POST", "/projects/directories/inspect", map[string]any{"path": extra["path"]}, &inspected))
	require.Equal(t, "https://github.com/org/repo", inspected["remote_url"])

	calls := gitCounter(t)
	_, got := addDirectory(t, c, p.ID, dirs, extra)
	require.LessOrEqual(t, len(calls()), 3)
	require.Equal(t, "https://github.com/org/repo", got.Repos[2].RemoteURL)
	require.Empty(t, got.Repos[0].RemoteURL)
	var again struct{ Project db.Project }
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &again))
	require.Equal(t, "https://github.com/org/repo", again.Project.Repos[2].RemoteURL)
	require.Zero(t, len(calls()), "reading a project runs no git")
}

// The refresh button reads the remotes again: it fills a directory saved
// before pages were recorded, follows a changed or removed remote, and leaves
// a directory that is not there as it was.
func TestReadRemotesCatchesUpByHand(t *testing.T) {
	store, c := newServer(t, nil)
	dirs := seedDirectories(t, 4, 0)
	git := func(dir string, args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git(dirs[1]["path"], "remote", "add", "origin", "git@github.com:org/b.git")
	git(dirs[3]["path"], "remote", "add", "origin", "git@github.com:org/d.git")
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Old", "directories": dirs}, &p))
	require.Equal(t, "https://github.com/org/d", p.Repos[3].RemoteURL)
	git(dirs[0]["path"], "remote", "add", "origin", "git@gitlab.com:group/a.git")
	git(dirs[1]["path"], "remote", "set-url", "origin", "https://tok@github.com/org/b2.git")
	require.NoError(t, os.RemoveAll(dirs[3]["path"]))

	calls := gitCounter(t)
	var got db.Project
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/directories/remotes", nil, &got))
	require.Len(t, calls(), 2, "one git call per Git directory that is there")
	require.Equal(t, "https://gitlab.com/group/a", got.Repos[0].RemoteURL)
	require.Equal(t, "https://github.com/org/b2", got.Repos[1].RemoteURL)
	require.Empty(t, got.Repos[2].RemoteURL, "a plain folder has no remote")
	require.Equal(t, "https://github.com/org/d", got.Repos[3].RemoteURL, "a directory that is gone keeps its page")
	stored, err := store.GetProject(p.ID)
	require.NoError(t, err)
	require.Equal(t, got.Repos, stored.Repos)

	git(dirs[0]["path"], "remote", "remove", "origin")
	var after db.Project
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/directories/remotes", nil, &after))
	require.Empty(t, after.Repos[0].RemoteURL, "a removed remote takes its page away")
}

// Chat links read "PR #12" in the repository a directory's saved remote page
// names (github_repos), so the project's detail answers it without git.
func TestProjectDetailNamesGitHubReposFromSavedPages(t *testing.T) {
	_, c := newServer(t, nil)
	dirs := seedDirectories(t, 2, 0)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Links", "directories": dirs}, &p))
	extra := seedDirectories(t, 1, 0)[0]
	out, err := exec.Command("git", "-C", extra["path"], "remote", "add", "origin", "git@github.com:org/repo.git").CombinedOutput()
	require.NoError(t, err, string(out))
	addDirectory(t, c, p.ID, dirs, extra)

	calls := gitCounter(t)
	var detail struct {
		GitHubRepos map[string]string `json:"github_repos"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &detail))
	require.Equal(t, map[string]string{extra["path"]: "org/repo"}, detail.GitHubRepos)
	require.Zero(t, len(calls()), "reading a project runs no git")
}
