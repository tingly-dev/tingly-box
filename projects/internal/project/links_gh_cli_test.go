package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

func TestGHCreatedReadsTheItemGitHubPrinted(t *testing.T) {
	cases := []struct {
		name, command, output string
		ok                    bool
		repo, kind            string
		number                int
	}{
		{"pr in another repo", "gh pr create -R tingly-dev/tingly-ssh --base main --title x --body-file - <<'EOF'\nsee gh issue create\nEOF",
			"https://github.com/tingly-dev/tingly-ssh/pull/13\n", true, "tingly-dev/tingly-ssh", db.LinkPR, 13},
		{"after cd", "cd /x && gh issue create --title t --body b", "Creating issue in acme/app\n\nhttps://github.com/acme/app/issues/7\n", true, "acme/app", db.LinkIssue, 7},
		{"one item printed twice", "gh pr create --fill", "https://github.com/acme/app/pull/2\nopened https://github.com/acme/app/pull/2\n", true, "acme/app", db.LinkPR, 2},
		{"chained with a view of another item", "gh pr create -R o/lib --fill; gh pr view https://github.com/o/other/pull/7", "https://github.com/o/lib/pull/3\nhttps://github.com/o/other/pull/7\n", false, "", "", 0},
		{"not a create", "echo https://github.com/acme/app/pull/5", "https://github.com/acme/app/pull/5", false, "", "", 0},
		{"gh pr view", "gh pr view 5 -R acme/app", "https://github.com/acme/app/pull/5", false, "", "", 0},
		{"pr create printing an issue URL", "gh pr create --fill", "https://github.com/acme/app/issues/5", false, "", "", 0},
		{"inside a heredoc body only", "cat <<'EOF'\ngh pr create\nEOF", "https://github.com/acme/app/pull/5", false, "", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo, kind, n, ok := ghCreated(c.command, c.output)
			require.Equal(t, c.ok, ok)
			if ok {
				assert.Equal(t, c.repo, repo.Slug())
				assert.Equal(t, c.kind, kind)
				assert.Equal(t, c.number, n)
			}
		})
	}
}

// A thread that opens a PR in another repository with gh by hand (the tools
// only reach its own origin) keeps it as a link of that repository, next to
// the one of its own: both are kept, each with its repository and URL.
func TestAPROpenedWithGhInAnotherRepoIsLinkedToThatRepo(t *testing.T) {
	gh := newFakeGitHub()
	gh.items[13] = github.Item{Number: 13, Title: "SOCKS5", State: "open", IsPR: true, URL: "https://github.com/tingly-dev/tingly-ssh/pull/13", Head: "feat/socks5", Base: "main"}
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Init("m")
		turn.Use("b1", "Bash", map[string]any{"command": "gh pr create -R tingly-dev/tingly-ssh --base main --head feat/socks5 --title SOCKS5 --body x"})
		turn.Result("b1", "https://github.com/tingly-dev/tingly-ssh/pull/13\n", false)
		turn.Use("b2", "Bash", map[string]any{"command": "echo https://github.com/tingly-dev/tingly-ssh/pull/99"})
		turn.Result("b2", "https://github.com/tingly-dev/tingly-ssh/pull/99\n", false)
		turn.Say("Opened https://github.com/tingly-dev/tingly-ssh/pull/13", 1, 1)
		return nil
	})
	l := newLinks(f.store, gh, nil)
	f.threads.links = func() *links.Service { return l }

	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "add a proxy"})
	require.NoError(t, err)
	// The thread's own PR, recorded by its tools.
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(ls []db.ThreadLink) []db.ThreadLink {
		return append(ls, db.ThreadLink{Kind: db.LinkPR, Repo: "tingly-dev/tingly-box", Number: 3439, URL: "https://github.com/tingly-dev/tingly-box/pull/3439", State: db.LinkStateOpen, Role: db.LinkOpened})
	}))
	f.report(t)

	var got []db.ThreadLink
	require.Eventually(t, func() bool {
		cur, err := f.store.GetThread(th.ID)
		require.NoError(t, err)
		got = cur.Links
		return len(got) == 2
	}, 5*time.Second, 20*time.Millisecond)
	byRepo := map[string]db.ThreadLink{}
	for _, k := range got {
		byRepo[k.Repo] = k
	}
	ssh := byRepo["tingly-dev/tingly-ssh"]
	assert.Equal(t, 13, ssh.Number)
	assert.Equal(t, db.LinkPR, ssh.Kind)
	assert.Equal(t, db.LinkOpened, ssh.Role)
	assert.Equal(t, "https://github.com/tingly-dev/tingly-ssh/pull/13", ssh.URL)
	assert.Equal(t, "feat/socks5", ssh.Head)
	assert.Equal(t, 3439, byRepo["tingly-dev/tingly-box"].Number, "the thread's own PR is kept")
	assert.NotContains(t, gh.called(), "read tingly-dev/tingly-ssh #99", "a URL a command only printed is not recorded")
	assert.Contains(t, gh.called(), "read tingly-dev/tingly-ssh #13")
}
