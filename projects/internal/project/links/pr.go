package links

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

const (
	// prFilesCacheFor is how long the files of one PR are kept, so that opening
	// its files one after the other asks GitHub once.
	prFilesCacheFor = 2 * time.Minute
)

type prFilesEntry struct {
	at    time.Time
	files []github.File
}

// PRFiles lists the files of a thread's PR k from GitHub, in the PR's own
// repository, kept for prFilesCacheFor.
func (l *Service) PRFiles(ctx context.Context, k *db.ThreadLink) ([]github.File, error) {
	repo, err := RepoOfLink(k)
	if err != nil {
		return nil, err
	}
	number := k.Number
	key := repo.Slug() + "#" + fmt.Sprint(number)
	l.filesMu.Lock()
	e, ok := l.files[key]
	l.filesMu.Unlock()
	if ok && l.Now().Sub(e.at) < prFilesCacheFor {
		return e.files, nil
	}
	files, err := l.gh.PRFiles(ctx, repo, number)
	if err != nil {
		return nil, err
	}
	l.filesMu.Lock()
	l.files[key] = prFilesEntry{at: l.Now(), files: files}
	l.filesMu.Unlock()
	return files, nil
}

// FillPR takes a new PR's title and description from the branch's commits the
// way `gh pr create --fill` does: one commit gives its subject and body; several
// give the branch name, spelled out, and a list of their subjects.
func FillPR(ctx context.Context, t *db.Thread) (title, body, source string) {
	if t.BaseBranch == "" {
		return t.Title, "", "commits"
	}
	var subjects, bodies []string
	// The base may only be on origin (a checkout that never made it locally).
	for _, ref := range []string{t.BaseBranch, "origin/" + t.BaseBranch} {
		out, err := gitcli.Run(ctx, t.Cwd, "log", "--reverse", "--format=%s%x1f%b%x1e", ref+"..refs/heads/"+t.Branch)
		if err != nil {
			continue
		}
		for _, rec := range strings.Split(out, "\x1e") {
			if rec = strings.Trim(rec, "\n"); rec != "" {
				s, b, _ := strings.Cut(rec, "\x1f")
				subjects, bodies = append(subjects, strings.TrimSpace(s)), append(bodies, strings.TrimSpace(b))
			}
		}
		break
	}
	switch len(subjects) {
	case 0:
		return t.Title, "", "commits"
	case 1:
		return subjects[0], bodies[0], "commit"
	}
	var b strings.Builder
	for _, s := range subjects {
		b.WriteString("- " + s + "\n")
	}
	return HumanBranch(t.Branch), strings.TrimSpace(b.String()), "commits"
}

// HumanBranch spells a branch name out as gh does: separators become spaces
// and the first letter is a capital.
func HumanBranch(name string) string {
	s := strings.NewReplacer("-", " ", "_", " ").Replace(name)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
