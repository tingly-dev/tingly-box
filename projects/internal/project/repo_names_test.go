package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestGitHubReposNamesEachGitDirectorysOrigin(t *testing.T) {
	widgets, other, plain := newRepo(t), newRepo(t), newRepo(t)
	run(t, widgets, "git", "remote", "add", "origin", "git@github.com:acme/widgets.git")
	run(t, other, "git", "remote", "add", "origin", "https://gitlab.com/acme/other.git")
	run(t, plain, "git", "remote", "add", "origin", "https://github.com/acme/plain.git")
	p := &db.Project{Repos: []db.Repo{
		{Path: widgets},
		{Path: other},
		// A plain directory is not a repository, whatever its origin.
		{Path: plain, Kind: db.RepoDirectory},
	}}
	s := &Service{}
	assert.Equal(t, map[string]string{widgets: "acme/widgets"}, s.GitHubRepos(context.Background(), p))

	// Read once, then remembered: a changed origin shows after repoNameTTL.
	run(t, widgets, "git", "remote", "set-url", "origin", "https://github.com/acme/renamed.git")
	assert.Equal(t, map[string]string{widgets: "acme/widgets"}, s.GitHubRepos(context.Background(), p))
}
