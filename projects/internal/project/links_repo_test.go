package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// otherRepo adds a second git directory to the fixture's project: a checkout
// of slug on branch, one commit ahead of main, whose pushes land in a bare
// repository of its own. It returns the checkout and the bare repository.
func (f *linksFixture) otherRepo(t *testing.T, slug, branch string) (string, string) {
	t.Helper()
	dir := realTempDir(t)
	run(t, dir, "git", "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi\n"), 0o644))
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-qm", "init")
	bare := t.TempDir()
	run(t, bare, "git", "init", "-q", "--bare", "-b", "main")
	url := "https://github.com/" + slug + ".git"
	run(t, dir, "git", "remote", "add", "origin", url)
	run(t, dir, "git", "config", "url."+bare+".insteadOf", url)
	run(t, dir, "git", "push", "-q", "origin", "main")
	run(t, dir, "git", "checkout", "-q", "-b", branch)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644))
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-qm", "other work")
	if f.gh.gitURLs == nil {
		f.gh.gitURLs = map[string]string{}
	}
	f.gh.gitURLs[slug] = bare
	p, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	p.Repos = append(p.Repos, db.Repo{Path: dir, BaseBranch: "main", Kind: db.RepoGit, WorkspaceMode: db.WorkspaceShared})
	require.NoError(t, f.store.SetProjectRepos(p.ID, p.Repos))
	return dir, bare
}

func bareHas(t *testing.T, bare, branch string) bool {
	t.Helper()
	return run(t, bare, "git", "branch", "--list", branch) != ""
}

func TestCreatePRWithAPathUsesThatCheckoutsOrigin(t *testing.T) {
	f := newLinksFixture(t)
	f.allowAll()
	dir, bare := f.otherRepo(t, "acme/gadgets", "feature")
	cs, _ := f.client(t, f.worker.ID)

	// A path below the checkout's top level finds the checkout.
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Gadget", "repo": filepath.Join(dir, "sub")})
	require.False(t, isErr, out)
	assert.Contains(t, out, "feature → main", "the branch checked out there, onto the repository's default branch")
	assert.Contains(t, out, "repository: acme/gadgets (checkout "+dir+")")
	assert.Contains(t, f.gh.called(), `create-pr acme/gadgets "Gadget" head=feature base=main draft=false`)
	assert.True(t, bareHas(t, bare, "feature"), "pushed to the other repository")
	assert.False(t, f.remoteHas(t, "feature"), "not to the thread's own")

	links, err := f.store.ThreadLinks(f.worker.ID)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, "acme/gadgets", links[0].Repo)
}

func TestCreatePRWithOwnerNameUsesTheProjectsCheckout(t *testing.T) {
	f := newLinksFixture(t)
	f.allowAll()
	dir, bare := f.otherRepo(t, "acme/gadgets", "feature")
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Gadget", "repo": "acme/gadgets"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "repository: acme/gadgets (checkout "+dir+")")
	assert.True(t, bareHas(t, bare, "feature"))

	// owner/name of the thread's own repository is the thread's own branch and base.
	out, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Own", "repo": "acme/widgets"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "tp/work → main")
	assert.True(t, f.remoteHas(t, "tp/work"))
}

func TestOwnerNameWithoutACheckout(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)

	// Pushing needs a checkout.
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "X", "repo": "acme/elsewhere"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "acme/elsewhere has no checkout")
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}

	// A read goes to GitHub directly and is not recorded.
	it := f.gh.add(db.LinkIssue, "Theirs", nil)
	out, isErr = f.call(t, cs, "view", map[string]any{"number": it.Number, "repo": "acme/elsewhere"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), "read acme/elsewhere #11")
	assert.Contains(t, out, "repository: acme/elsewhere (no checkout of it in this project)")

	// A write is put to the user even where the project auto-approves it.
	f.setAuto(t, GitHubPublish)
	f.answer = func(Approval) (bool, string) { return false, "" }
	out, isErr = f.call(t, cs, "comment", map[string]any{"number": it.Number, "body": "hi", "repo": "acme/elsewhere"})
	require.True(t, isErr, out)
	require.Len(t, f.approvals, 1)
	assert.Contains(t, f.approvals[0].Reason, "repository acme/elsewhere is not one of this project's")
	for _, c := range f.gh.called() {
		assert.False(t, strings.HasPrefix(c, "comment "), "nothing was posted: %s", c)
	}

	// The thread's own repository, auto-approved, does not ask.
	out, isErr = f.call(t, cs, "comment", map[string]any{"number": it.Number, "body": "hi"})
	require.False(t, isErr, out)
	assert.Len(t, f.approvals, 1)
	assert.Contains(t, f.gh.called(), `comment acme/widgets #11 "hi"`)
}

func TestRepoPathsOutsideTheProjectAreRefused(t *testing.T) {
	f := newLinksFixture(t)
	f.allowAll()
	cs, _ := f.client(t, f.worker.ID)

	outside := newRepo(t)
	link := filepath.Join(f.repo, "escape")
	require.NoError(t, os.Symlink(outside, link))
	for _, repo := range []string{
		outside,                           // another checkout
		filepath.Join(f.repo, "..", ".."), // a parent, through ..
		link,                              // a symlink inside that points out
		"/nonexistent/checkout",           // nothing there
		"relative/path/to/repo",           // not absolute, not owner/name
		"acme/widgets.git",                // not owner/name
		"https://github.com/acme/widgets", // a URL is not accepted
	} {
		out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "X", "repo": repo})
		require.True(t, isErr, "%s: %s", repo, out)
		assert.NotContains(t, out, "opened PR", repo)
	}
	out, _ := f.call(t, cs, "create_pr", map[string]any{"title": "X", "repo": outside})
	assert.Contains(t, out, "outside this thread's working directory and the project's directories")
	out, _ = f.call(t, cs, "view", map[string]any{"number": 1, "repo": "relative/path/to/repo"})
	assert.Contains(t, out, "neither an absolute path to a checkout nor a GitHub repository as owner/name")
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}
	assert.Empty(t, f.approvals, "nothing reached the user")
}

func TestARepoPathThatIsANonGitDirectoryInsideARootIsRefused(t *testing.T) {
	f := newLinksFixture(t)
	// A project directory that is not a git repository, inside a git
	// repository: git would find the outer one, which is not in the project.
	outer := newRepo(t)
	plain := filepath.Join(outer, "plain")
	require.NoError(t, os.MkdirAll(plain, 0o755))
	p, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.SetProjectRepos(p.ID, append(p.Repos, db.Repo{Path: plain, Kind: db.RepoDirectory})))
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "X", "repo": plain})
	require.True(t, isErr, out)
	assert.Contains(t, out, "is not a git checkout inside")
}

// noRepoThread moves the worker out of any checkout, as a thread started
// without a directory in a project with several is.
func (f *linksFixture) noRepoThread(t *testing.T) {
	t.Helper()
	f.worker.Cwd, f.worker.RepoPath, f.worker.Branch, f.worker.BaseBranch = realTempDir(t), "", "", ""
	require.NoError(t, f.store.SaveThread(f.worker))
}

func TestBranchInOneOfSeveralReposIsUsedAndNamed(t *testing.T) {
	f := newLinksFixture(t)
	f.allowAll()
	dir, bare := f.otherRepo(t, "acme/gadgets", "feature")
	f.otherRepo(t, "acme/gizmos", "other")
	f.noRepoThread(t)
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Gadget", "head": "feature"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "repository: acme/gadgets (checkout "+dir+")")
	assert.True(t, bareHas(t, bare, "feature"))

	// Without a branch to look for, the thread has to say.
	out, isErr = f.call(t, cs, "view", map[string]any{"number": 11})
	require.True(t, isErr, out)
	assert.Contains(t, out, "pass repo")
}

func TestBranchInSeveralReposIsAmbiguous(t *testing.T) {
	f := newLinksFixture(t)
	f.allowAll()
	a, _ := f.otherRepo(t, "acme/gadgets", "feature")
	b, _ := f.otherRepo(t, "acme/gizmos", "feature")
	f.noRepoThread(t)
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "X", "head": "feature"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "branch feature is in more than one of the project's repositories")
	assert.Contains(t, out, a)
	assert.Contains(t, out, b)
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}

	// Naming the repository settles it.
	out, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "X", "head": "feature", "repo": "acme/gizmos"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), `create-pr acme/gizmos "X" head=feature base=main draft=false`)
}

func TestOmittedRepoInAMultiRepoProjectNamesTheThreadsOwn(t *testing.T) {
	f := newLinksFixture(t)
	f.otherRepo(t, "acme/gadgets", "feature")
	// The project lists the thread's own directory as well: two git directories.
	p, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.SetProjectRepos(p.ID, append(p.Repos, db.Repo{Path: f.repo, Kind: db.RepoGit})))
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "tp/work → main")
	assert.Contains(t, out, "repository: acme/widgets (checkout "+f.repo+")")
}

func TestOmittedRepoInASingleRepoProjectIsAsBefore(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.False(t, isErr, out)
	assert.NotContains(t, out, "repository:", "nothing to tell apart")
	assert.Contains(t, f.gh.called(), `create-pr acme/widgets "Add a" head=tp/work base=main draft=false`)
}

func TestViewCacheIsPerRepository(t *testing.T) {
	f := newLinksFixture(t)
	f.otherRepo(t, "acme/gadgets", "feature")
	it := f.gh.add(db.LinkIssue, "Here", nil)
	cs, _ := f.client(t, f.worker.ID)

	_, isErr := f.call(t, cs, "view", map[string]any{"number": it.Number})
	require.False(t, isErr)
	_, isErr = f.call(t, cs, "view", map[string]any{"number": it.Number, "repo": "acme/gadgets"})
	require.False(t, isErr)
	assert.Contains(t, f.gh.called(), "read acme/widgets #11")
	assert.Contains(t, f.gh.called(), "read acme/gadgets #11", "the same number in another repository is read, not served from the cache")
}
