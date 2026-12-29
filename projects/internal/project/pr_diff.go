package project

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// A PR's diff is read from this checkout's refs when they hold both of its
// branches (no network, no token, and it is fast). When they do not (a branch
// another machine pushed, one that was deleted) GitHub's own list of the PR's
// files can stand in, but that is switched off (Threads.remoteDiff): it costs
// requests, so for now the PR says its branches are not here. See
// .design/github-tools.md, "A PR's diff".

func githubStatus(s string) string {
	switch s {
	case "added", "renamed", "copied":
		return s
	case "removed":
		return "deleted"
	}
	return "modified"
}

// remotePRDiff is the summary of a PR from GitHub's list of its files. A file
// without a patch and without changed lines is binary (or only moved).
func remotePRDiff(number int, base, head string, files []github.File) gitcli.Diff {
	d := gitcli.Diff{Number: number, Base: base, Head: head, Source: "github"}
	list := make([]gitcli.DiffFile, 0, len(files))
	for _, f := range files {
		list = append(list, gitcli.DiffFile{
			Path: f.Path, OldPath: f.OldPath, Status: githubStatus(f.Status),
			Additions: f.Additions, Deletions: f.Deletions,
			Binary:    f.Patch == "" && f.Additions+f.Deletions == 0 && f.Status != "renamed" && f.Status != "copied",
			Generated: gitcli.GeneratedPath(f.Path),
		})
	}
	d.SetFiles(list)
	return d
}

// remotePRFileDiff is one file's patch from GitHub's list. GitHub sends the
// hunks only, so the header git would have printed is put back for the viewer.
func remotePRFileDiff(files []github.File, path string) (gitcli.FileDiff, error) {
	for _, f := range files {
		if f.Path != path {
			continue
		}
		d := gitcli.FileDiff{Path: path}
		switch {
		case f.Patch == "" && f.Additions+f.Deletions == 0:
			d.Binary = true
		case f.Patch == "" || len(f.Patch) > gitcli.MaxFilePatch:
			d.TooLarge = true
		default:
			old := f.OldPath
			if old == "" {
				old = f.Path
			}
			header := fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", old, f.Path, old, f.Path)
			d.Patch, d.LinesCut = gitcli.CutLongLines(header + f.Patch + "\n")
		}
		return d, nil
	}
	return gitcli.FileDiff{}, fmt.Errorf("%s is not one of the PR's files", path)
}

// prOf is the PR a thread holds a link to, and only an open one: its diff is
// what is being reviewed; a merged or closed PR has nothing left to review.
// repo picks the repository; it may be left out when the thread has the
// number in one repository only.
func prOf(t *db.Thread, repo string, number int) (db.ThreadLink, error) {
	var prs []db.ThreadLink
	for _, k := range links.WithNumber(t.Links, repo, number) {
		if k.Kind == db.LinkPR {
			prs = append(prs, k)
		}
	}
	switch {
	case len(prs) == 0:
		return db.ThreadLink{}, fmt.Errorf("%s is not one of this thread's PRs", wantedRef(repo, number))
	case len(prs) > 1:
		return db.ThreadLink{}, fmt.Errorf("this thread has PR #%d in several repositories (%s): pass repo", number, strings.Join(links.Repos(prs), ", "))
	}
	k := prs[0]
	if k.State != db.LinkStateOpen {
		return k, fmt.Errorf("PR %s is %s: only an open PR's changes are shown", links.Ref(k, t.Links), k.State)
	}
	if k.Head == "" || k.Base == "" {
		return k, fmt.Errorf("PR %s has not been read from GitHub yet: refresh it and try again", links.Ref(k, t.Links))
	}
	return k, nil
}

// wantedRef names a PR as it was asked for: "owner/name#12" or "#12".
func wantedRef(repo string, number int) string {
	if repo != "" {
		return repo + "#" + strconv.Itoa(number)
	}
	return "#" + strconv.Itoa(number)
}

func (m *Threads) linksOrNil() *links.Service {
	if m.links == nil {
		return nil
	}
	return m.links()
}

// prDiffSource finds one of a thread's open PRs and where its diff is read:
// the checkout when it is a checkout of the PR's repository and holds both
// branches (a PR of another repository may have branches of the same names
// here), else GitHub when that read is switched on (links), else
// errNoLocalRefs.
func (m *Threads) prDiffSource(ctx context.Context, threadID, repo string, number int) (t *db.Thread, k db.ThreadLink, links *links.Service, err error) {
	if t, err = m.store.GetThread(threadID); err != nil {
		return nil, k, nil, err
	}
	if k, err = prOf(t, repo, number); err != nil {
		return nil, k, nil, err
	}
	if t.Cwd != "" && checkoutOf(ctx, t.Cwd, k.Repo) {
		if _, err = gitcli.LocalPRRange(ctx, t.Cwd, k.Base, k.Head); err == nil {
			return t, k, nil, nil
		}
	}
	if links = m.linksOrNil(); links == nil || !m.remoteDiff {
		return nil, k, nil, gitcli.ErrNoLocalRefs
	}
	return t, k, links, nil
}

// checkoutOf says whether dir may be a checkout of repo (owner/name): its
// origin is that repository on GitHub, or not a GitHub repository it can name
// (no origin, another host). Only an origin that names another repository
// rules it out.
func checkoutOf(ctx context.Context, dir, repo string) bool {
	origin, err := github.OriginRepo(ctx, dir)
	return err != nil || links.SameRepo(origin.Slug(), repo)
}

// PRDiff returns the changes of one of a thread's open PRs: number in repo,
// or in the one repository the thread has it in when repo is empty.
func (m *Threads) PRDiff(ctx context.Context, threadID, repo string, number int) (gitcli.Diff, error) {
	t, k, links, err := m.prDiffSource(ctx, threadID, repo, number)
	if err != nil {
		return gitcli.Diff{}, err
	}
	if links == nil {
		return gitcli.LocalPRDiff(ctx, t.Cwd, number, k.Base, k.Head)
	}
	files, err := links.PRFiles(ctx, &k)
	if err != nil {
		return gitcli.Diff{}, err
	}
	return remotePRDiff(number, k.Base, k.Head, files), nil
}

// PRDiffFile returns one file of one of a thread's open PRs (see PRDiff).
func (m *Threads) PRDiffFile(ctx context.Context, threadID, repo string, number int, path, oldPath string) (gitcli.FileDiff, error) {
	t, k, links, err := m.prDiffSource(ctx, threadID, repo, number)
	if err != nil {
		return gitcli.FileDiff{}, err
	}
	if links == nil {
		return gitcli.LocalPRFileDiff(ctx, t.Cwd, k.Base, k.Head, path, oldPath)
	}
	files, err := links.PRFiles(ctx, &k)
	if err != nil {
		return gitcli.FileDiff{}, err
	}
	return remotePRFileDiff(files, path)
}

// MergeDraft is what the merge dialog starts from: the words of the PR, as
// `gh pr create --fill` and `gh pr merge` take them.
type MergeDraft struct {
	// Number is the open PR of the thread's branch, 0 when there is none yet.
	Number int `json:"number"`
	// Source is "pr" (the open PR's own title and description, read from
	// GitHub now), "commit" (the branch's one commit) or "commits" (several).
	Source string `json:"source"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// MergeDraft reads the title and description a merge starts from.
func (m *Threads) MergeDraft(ctx context.Context, threadID string) (MergeDraft, error) {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return MergeDraft{}, err
	}
	if t.Branch == "" {
		return MergeDraft{}, errors.New("this thread has no worktree branch to merge")
	}
	for _, k := range t.Links {
		if k.Kind == db.LinkPR && k.State == db.LinkStateOpen && k.Head == t.Branch {
			// The description is not recorded, so GitHub is asked, unless its budget is spent.
			if l := m.linksOrNil(); l != nil && l.PausedUntil().IsZero() {
				if repo, err := links.RepoOfLink(&k); err == nil {
					if _, it, err := l.Read(ctx, repo, k.Number); err == nil && it.IsPR {
						return MergeDraft{Number: k.Number, Source: "pr", Title: it.Title, Body: strings.TrimSpace(it.Body)}, nil
					}
				}
			}
			// GitHub could not be read: the record's own title is still the PR's.
			return MergeDraft{Number: k.Number, Source: "pr", Title: k.Title}, nil
		}
	}
	title, body, source := links.FillPR(ctx, t)
	return MergeDraft{Source: source, Title: title, Body: body}, nil
}
