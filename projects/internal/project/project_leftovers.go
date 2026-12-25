package project

// What a project leaves on disk: its own directory, its threads' worktrees
// and their local branches, listed for the user to remove by hand or keep.
// Projects only reads here (stat, sizes, git worktree list / status /
// rev-list) and removes nothing; deleting a project is a soft delete
// (Service.DeleteProject). See .design/project-deletion.md.

import (
	"context"
	"path/filepath"
	"sort"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Leftover kinds, in the order they are listed.
const (
	LeftoverProjectDir = "project_dir" // memory, library (uploads, outputs, scratch, caches), skills, settings
	LeftoverWorktree   = "worktree"    // a thread's worktree inside its repository
	LeftoverBranch     = "branch"      // a thread's local branch in its repository
)

// ProjectLeftover is one thing of the project's still on disk.
type ProjectLeftover struct {
	Kind string `json:"kind" enum:"project_dir,worktree,branch"`
	// Path is the directory (project_dir, worktree); a branch has none.
	Path        string `json:"path,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Branch      string `json:"branch,omitempty"`
	ThreadTitle string `json:"thread_title,omitempty"`
	ThreadSeq   int    `json:"thread_seq,omitempty"`
	// Bytes is a directory's size; 0 for a branch.
	Bytes int64 `json:"bytes"`
	// Uncommitted: the worktree has changes that were never committed.
	Uncommitted bool `json:"uncommitted,omitempty"`
	// Unpushed: the branch has commits no remote has, the only copy.
	Unpushed bool `json:"unpushed,omitempty"`
}

// ProjectLeftovers is everything a project still has on disk.
type ProjectLeftovers struct {
	ProjectID   string            `json:"project_id"`
	ProjectName string            `json:"project_name"`
	Items       []ProjectLeftover `json:"items"`
	BytesTotal  int64             `json:"bytes_total"`
}

// Leftovers lists what a project, deleted or not, still has on disk. It
// changes nothing.
func (s *Service) Leftovers(ctx context.Context, projectID string) (*ProjectLeftovers, error) {
	p, err := s.Store.GetProjectAny(projectID)
	if err != nil {
		return nil, err
	}
	if p.Type == db.ProjectFolder {
		return nil, ErrDeleteFolder
	}
	threads, err := s.Store.ListThreads(p.ID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(threads, func(i, j int) bool { return threads[i].CreatedAt.Before(threads[j].CreatedAt) })

	r := &ProjectLeftovers{ProjectID: p.ID, ProjectName: p.Name, Items: []ProjectLeftover{}}
	if dir := s.Layout.Dir(p.ID); utils.DirExists(dir) {
		r.Items = append(r.Items, ProjectLeftover{Kind: LeftoverProjectDir, Path: dir, Bytes: dirSize(dir)})
	}
	var branches []ProjectLeftover
	seen := map[string]bool{}
	for _, t := range threads {
		if t.RepoPath == "" {
			continue
		}
		repo := filepath.Clean(t.RepoPath)
		// A thread's own worktree: never the repository itself (a shared
		// checkout is the user's), only a directory git registers for it.
		if cwd := filepath.Clean(t.Cwd); t.Cwd != "" && cwd != repo && utils.DirExists(cwd) && registeredWorktree(repo, cwd) {
			st, _ := gitcli.Run(ctx, cwd, "status", "--porcelain")
			r.Items = append(r.Items, ProjectLeftover{Kind: LeftoverWorktree, Path: cwd, Repo: repo, Branch: t.Branch,
				ThreadTitle: t.Title, ThreadSeq: t.Seq, Bytes: dirSize(cwd), Uncommitted: st != ""})
		}
		if key := repo + "\x00" + t.Branch; t.Branch != "" && !seen[key] && gitcli.BranchExists(ctx, repo, t.Branch) {
			seen[key] = true
			n, _ := gitcli.Run(ctx, repo, "rev-list", "--count", "refs/heads/"+t.Branch, "--not", "--remotes")
			branches = append(branches, ProjectLeftover{Kind: LeftoverBranch, Repo: repo, Branch: t.Branch,
				ThreadTitle: t.Title, ThreadSeq: t.Seq, Unpushed: n != "" && n != "0"})
		}
	}
	r.Items = append(r.Items, branches...)
	for _, it := range r.Items {
		r.BytesTotal += it.Bytes
	}
	return r, nil
}
