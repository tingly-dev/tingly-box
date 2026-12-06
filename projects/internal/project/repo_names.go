package project

import (
	"context"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// repoNameTTL is how long a directory's origin, read once, is taken as still
// true: the project page asks on every load, and an origin rarely changes.
const repoNameTTL = time.Minute

type repoName struct {
	slug string
	at   time.Time
}

// repoNames remembers owner/name of each directory's origin for repoNameTTL.
type repoNames struct {
	mu    sync.Mutex
	byDir map[string]repoName
}

func (r *repoNames) get(ctx context.Context, dir string, now time.Time) string {
	r.mu.Lock()
	cached, ok := r.byDir[dir]
	r.mu.Unlock()
	if ok && now.Sub(cached.at) < repoNameTTL {
		return cached.slug
	}
	slug := ""
	if repo, err := originRepo(ctx, dir); err == nil {
		slug = repo.Slug()
	}
	r.mu.Lock()
	if r.byDir == nil {
		r.byDir = map[string]repoName{}
	}
	r.byDir[dir] = repoName{slug: slug, at: now}
	r.mu.Unlock()
	return slug
}

// GitHubRepos is owner/name on github.com of each of the project's git
// directories, by path, as its origin says; a directory without a GitHub
// origin is left out. The page uses it to link "PR #12" in a message to the
// right repository (.design/chat-references.md).
func (s *Service) GitHubRepos(ctx context.Context, p *db.Project) map[string]string {
	out := map[string]string{}
	for _, r := range p.Repos {
		if p.EffectiveRepo(r).Kind != db.RepoGit || r.Path == "" {
			continue
		}
		if slug := s.repoNames.get(ctx, r.Path, time.Now()); slug != "" {
			out[r.Path] = slug
		}
	}
	return out
}
