package project

import (
	"net/url"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// GitHubRepos is owner/name on github.com of each of the project's git
// directories, by path, read from the remote page saved with the directory
// (Repo.RemoteURL, see RemoteURL); a directory without a GitHub page is left
// out. It runs no git: the page asks on every load. The page uses it to link
// "PR #12" in a message to the right repository (.design/chat-references.md).
func GitHubRepos(p *db.Project) map[string]string {
	out := map[string]string{}
	for _, r := range p.Repos {
		if p.EffectiveRepo(r).Kind != db.RepoGit || r.Path == "" {
			continue
		}
		if repo, ok := githubRepoOfPage(r.RemoteURL); ok {
			out[r.Path] = repo.Slug()
		}
	}
	return out
}

// githubRepoOfPage reads owner/name from a repository page on github.com,
// https://github.com/owner/name as WebURL writes it.
func githubRepoOfPage(page string) (github.GitHubRepo, bool) {
	u, err := url.Parse(page)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !github.IsGitHubHost(u.Hostname()) || u.Port() != "" {
		return github.GitHubRepo{}, false
	}
	return github.RepoOfPath(u.Path)
}
