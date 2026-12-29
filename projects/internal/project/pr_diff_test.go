package project

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

func TestPRDiffOfAThreadsOpenPRIsReadLocally(t *testing.T) {
	f, th, gh, _ := mergeFixture(t)
	addOpenPR(t, f, th, 12)
	d, err := f.threads.PRDiff(context.Background(), th.ID, "", 12)
	require.NoError(t, err)
	assert.Equal(t, "local", d.Source)
	assert.Equal(t, 12, d.Number)
	assert.Equal(t, th.Branch, d.Head)
	require.Len(t, d.Files, 1)
	assert.Equal(t, "feature.txt", d.Files[0].Path)
	assert.Empty(t, gh.called(), "GitHub is not asked when the checkout has the branches")
}

func TestPRDiffOfAFinishedOrUnknownPRIsRefused(t *testing.T) {
	f, th, _, _ := mergeFixture(t)
	addOpenPR(t, f, th, 12)
	_, err := f.threads.PRDiff(context.Background(), th.ID, "", 99)
	assert.ErrorContains(t, err, "not one of this thread's PRs")
	for _, state := range []string{db.LinkStateMerged, db.LinkStateClosed} {
		require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink { l[0].State = state; return l }))
		_, err = f.threads.PRDiff(context.Background(), th.ID, "", 12)
		assert.ErrorContains(t, err, "only an open PR's changes are shown", state)
		_, err = f.threads.PRDiffFile(context.Background(), th.ID, "", 12, "feature.txt", "")
		assert.Error(t, err, state)
	}
}

// With GitHub's read switched off (the default), a PR whose branches are not
// here says so and GitHub is not asked.
func TestPRDiffOfABranchNotHereIsRefusedWithoutAskingGitHub(t *testing.T) {
	f, th, gh, _ := mergeFixture(t)
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 12, State: db.LinkStateOpen, Head: "someone-elses", Base: "main", Role: db.LinkOpened})
	}))
	_, err := f.threads.PRDiff(context.Background(), th.ID, "", 12)
	assert.ErrorIs(t, err, gitcli.ErrNoLocalRefs)
	_, err = f.threads.PRDiffFile(context.Background(), th.ID, "", 12, "a.go", "")
	assert.ErrorIs(t, err, gitcli.ErrNoLocalRefs)
	assert.Empty(t, gh.called(), "GitHub is not asked")
}

func TestPRDiffOfABranchNotHereComesFromGitHubOnceWhenSwitchedOn(t *testing.T) {
	f, th, gh, _ := mergeFixture(t)
	f.threads.remoteDiff = true
	gh.prFiles = map[int][]github.File{12: {
		{Path: "a.go", Status: "modified", Additions: 1, Deletions: 1, Patch: "@@ -1 +1 @@\n-a\n+b"},
		{Path: "b.go", Status: "added", Additions: 1, Patch: "@@ -0,0 +1 @@\n+c"},
	}}
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 12, State: db.LinkStateOpen, Head: "someone-elses", Base: "main", Role: db.LinkOpened})
	}))
	d, err := f.threads.PRDiff(context.Background(), th.ID, "", 12)
	require.NoError(t, err)
	assert.Equal(t, "github", d.Source)
	require.Len(t, d.Files, 2)
	fd, err := f.threads.PRDiffFile(context.Background(), th.ID, "", 12, "a.go", "")
	require.NoError(t, err)
	assert.Contains(t, fd.Patch, "+b")
	_, err = f.threads.PRDiffFile(context.Background(), th.ID, "", 12, "b.go", "")
	require.NoError(t, err)
	n := 0
	for _, c := range gh.called() {
		if strings.HasPrefix(c, "files ") {
			n++
		}
	}
	assert.Equal(t, 1, n, "the PR's files are asked for once while its files are opened one after the other")
}

func TestMergeDraftIsThePRsOwnWordsOrTheCommits(t *testing.T) {
	f, th, gh, _ := mergeFixture(t)
	draft, err := f.threads.MergeDraft(context.Background(), th.ID)
	require.NoError(t, err)
	subject := run(t, f.repo, "git", "log", "-1", "--format=%s", th.Branch)
	assert.Equal(t, MergeDraft{Source: "commit", Title: subject}, draft, "one commit: its subject, as gh pr create --fill")

	for _, s := range []string{"second step", "third step"} {
		run(t, th.Cwd, "git", "commit", "-q", "--allow-empty", "-m", s)
	}
	draft, err = f.threads.MergeDraft(context.Background(), th.ID)
	require.NoError(t, err)
	assert.Equal(t, "commits", draft.Source)
	assert.Equal(t, links.HumanBranch(th.Branch), draft.Title)
	assert.Equal(t, fmt.Sprintf("- %s\n- second step\n- third step", subject), draft.Body)

	// With an open PR the draft is what the PR says now on GitHub, not what was recorded.
	pr := gh.add(db.LinkPR, "Edited on GitHub", func(it *github.Item) { it.Head, it.Base, it.Body = th.Branch, "main", "The description.\n" })
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: pr.Number, Title: "Old title", State: db.LinkStateOpen, Head: th.Branch, Base: "main"})
	}))
	draft, err = f.threads.MergeDraft(context.Background(), th.ID)
	require.NoError(t, err)
	assert.Equal(t, MergeDraft{Number: pr.Number, Source: "pr", Title: "Edited on GitHub", Body: "The description."}, draft)
}

func TestHumanBranch(t *testing.T) {
	assert.Equal(t, "Fix the bug", links.HumanBranch("fix-the-bug"))
	assert.Equal(t, "Add feature 20925b", links.HumanBranch("add_feature-20925b"))
	assert.Equal(t, "", links.HumanBranch(""))
}

func TestRemotePRDiffFromGitHubsFiles(t *testing.T) {
	files := []github.File{
		{Path: "a.go", Status: "modified", Additions: 2, Deletions: 1, Patch: "@@ -1,2 +1,3 @@\n x\n-y\n+z\n+w"},
		{Path: "new/b.go", OldPath: "old/b.go", Status: "renamed", Additions: 1, Patch: "@@ -1 +1,2 @@\n x\n+y"},
		{Path: "gone.txt", Status: "removed", Deletions: 3, Patch: "@@ -1,3 +0,0 @@\n-a\n-b\n-c"},
		{Path: "pic.png", Status: "added"},
		{Path: "huge.txt", Status: "modified", Additions: 90000},
		{Path: "package-lock.json", Status: "modified", Additions: 1, Patch: "@@ -1 +1 @@\n-a\n+b"},
	}
	d := remotePRDiff(7, "main", "feature", files)
	assert.Equal(t, "github", d.Source)
	assert.Equal(t, 90004, d.Additions)
	require.Len(t, d.Files, 6)
	assert.Equal(t, "deleted", d.Files[2].Status)
	assert.True(t, d.Files[3].Binary)
	assert.False(t, d.Files[4].Binary, "a file with changes and no patch is too large, not binary")
	assert.True(t, d.Files[5].Generated)

	fd, err := remotePRFileDiff(files, "new/b.go")
	require.NoError(t, err)
	assert.Contains(t, fd.Patch, "diff --git a/old/b.go b/new/b.go")
	assert.Contains(t, fd.Patch, "@@ -1 +1,2 @@")
	assert.True(t, strings.HasSuffix(fd.Patch, "+y\n"))
	big, _ := remotePRFileDiff(files, "huge.txt")
	assert.True(t, big.TooLarge)
	bin, _ := remotePRFileDiff(files, "pic.png")
	assert.True(t, bin.Binary)
	_, err = remotePRFileDiff(files, "nope")
	assert.Error(t, err)

	empty := remotePRDiff(7, "main", "feature", nil)
	b, err := json.Marshal(empty)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"files":[]`)
}

// Two PRs of one thread with the same number in two repositories: each is
// addressed by its repository, and only the checkout's own repository's PR is
// read from the checkout, even when the other's branches have the same names.
func TestPRDiffIsAddressedByRepository(t *testing.T) {
	f, th, gh, _ := mergeFixture(t)
	addOpenPR(t, f, th, 12)
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/other", Number: 12, State: db.LinkStateOpen, Head: th.Branch, Base: th.BaseBranch, Role: db.LinkOpened})
	}))
	_, err := f.threads.PRDiff(context.Background(), th.ID, "", 12)
	assert.ErrorContains(t, err, "acme/other", "a number in two repositories needs its repository")

	d, err := f.threads.PRDiff(context.Background(), th.ID, "acme/widgets", 12)
	require.NoError(t, err)
	assert.Equal(t, "local", d.Source)

	_, err = f.threads.PRDiff(context.Background(), th.ID, "acme/other", 12)
	assert.ErrorIs(t, err, gitcli.ErrNoLocalRefs, "another repository's PR is never read from this checkout")
	assert.Empty(t, gh.called())
}
