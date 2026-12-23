package project

import (
	"context"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWebURL(t *testing.T) {
	for _, tc := range []struct{ remote, want string }{
		{"git@github.com:org/repo.git", "https://github.com/org/repo"},
		{"git@github.com:org/repo", "https://github.com/org/repo"},
		{"ssh://git@github.com/org/repo.git", "https://github.com/org/repo"},
		{"ssh://git@github.com:22/org/repo.git", "https://github.com/org/repo"},
		{"git+ssh://git@github.com/org/repo.git", "https://github.com/org/repo"},
		{"https://github.com/org/repo.git", "https://github.com/org/repo"},
		{"https://github.com/org/repo/", "https://github.com/org/repo"},
		{"  https://GitHub.com/Org/Repo.git\n", "https://github.com/Org/Repo"},
		{"git://github.com/org/repo.git", "https://github.com/org/repo"},
		// Credentials, query and fragment never come back.
		{"https://x-access-token:ghp_SECRET@github.com/org/repo.git", "https://github.com/org/repo"},
		{"https://user:pa%40ss@gitlab.com/group/repo.git", "https://gitlab.com/group/repo"},
		{"https://oauth2:glpat-SECRET@gitlab.example.com/g/sub/repo.git?token=x#frag", "https://gitlab.example.com/g/sub/repo"},
		// GitLab subgroups, Gitea, Bitbucket, a self-hosted web port.
		{"git@gitlab.com:group/sub/repo.git", "https://gitlab.com/group/sub/repo"},
		{"git@gitea.example.org:team/repo.git", "https://gitea.example.org/team/repo"},
		{"git@bitbucket.org:team/repo.git", "https://bitbucket.org/team/repo"},
		{"https://git.example.com:3000/team/repo.git", "https://git.example.com:3000/team/repo"},
		{"http://10.0.0.5/team/repo.git", "http://10.0.0.5/team/repo"},
		// No clear page: empty.
		{"", ""},
		{"/home/me/repo.git", ""},
		{"../repo", ""},
		{"file:///srv/git/repo.git", ""},
		{"C:\\repos\\repo", ""},
		{"ssh://git@git.example.com:2222/team/repo.git", ""},
		{"git@github.com:/abs/repo.git", ""},
		{"git@myalias:org/repo.git", ""},
		{"git@github.com-work:org/repo.git", ""},
		{"ssh://git@host/~user/repo.git", ""},
		{"git@ssh.dev.azure.com:v3/org/project/repo", ""},
		{"https://github.com/repo.git", ""},
		{"https://github.com/org/../repo", ""},
		{"ext::ssh -i key host %S repo", ""},
		{"ftp://github.com/org/repo.git", ""},
		{"https://[::1]/org/repo.git", ""},
	} {
		require.Equal(t, tc.want, WebURL(tc.remote), tc.remote)
	}
}

func TestRemoteURLPrefersOrigin(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	run("init", "-q")
	require.Empty(t, RemoteURL(context.Background(), dir))
	run("remote", "add", "upstream", "git@gitlab.com:up/repo.git")
	require.Equal(t, "https://gitlab.com/up/repo", RemoteURL(context.Background(), dir), "no origin: the first remote")
	run("remote", "add", "origin", "https://tok@github.com/me/repo.git")
	require.Equal(t, "https://github.com/me/repo", RemoteURL(context.Background(), dir))
}
