package project

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
)

func TestGitHubReposReadsTheSavedRemotePage(t *testing.T) {
	p := &db.Project{Repos: []db.Repo{
		{Path: "/w/widgets", RemoteURL: "https://github.com/acme/widgets"},
		{Path: "/w/www", RemoteURL: "https://www.github.com/acme/site"},
		{Path: "/w/lab", RemoteURL: "https://gitlab.com/acme/lab"},
		{Path: "/w/none"},
		{Path: "/w/deep", RemoteURL: "https://github.com/acme/widgets/tree/main"},
		{Path: "/w/port", RemoteURL: "https://github.com:8443/acme/widgets"},
		// A plain directory is not a repository, whatever its page.
		{Path: "/w/plain", Kind: db.RepoDirectory, RemoteURL: "https://github.com/acme/plain"},
	}}
	assert.Equal(t, map[string]string{"/w/widgets": "acme/widgets", "/w/www": "acme/site"}, GitHubRepos(p))
	assert.Equal(t, map[string]string{}, GitHubRepos(&db.Project{}))
}

// What a directory's remote is saved as is what chat links read: every
// spelling of a github.com origin comes out as the same owner/name.
func TestGitHubReposFollowsWebURL(t *testing.T) {
	for _, remote := range []string{
		"git@github.com:acme/widgets.git",
		"ssh://git@github.com/acme/widgets.git",
		"https://x-access-token:ghp_SECRET@github.com/acme/widgets.git",
		"https://github.com/acme/widgets",
	} {
		p := &db.Project{Repos: []db.Repo{{Path: "/w", RemoteURL: gitcli.WebURL(remote)}}}
		assert.Equal(t, map[string]string{"/w": "acme/widgets"}, GitHubRepos(p), remote)
	}
}
