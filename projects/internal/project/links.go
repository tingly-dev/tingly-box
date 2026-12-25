package project

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Links runs the issue and PR tools and keeps the records they leave current.
// See .design/github-tools.md.
type Links struct {
	store *db.Store
	gh    github.Client
	// ToolRule is the permission rule an approval names a tool by (the host
	// MCP server's name for it); the runtime sets it, see newLinks.
	ToolRule func(tool string) string
	// changed is told which thread's links changed; it publishes the thread.
	changed func(threadID string)
	// Approve asks the user about a call that is outside what a thread may do
	// on its own (the runtime's thread approval); nil means there is nobody to ask.
	Approve Approver
	// Events is told which of a thread's PRs were merged or closed, once each
	// (the coordinator hears them); nil in a host without a coordinator.
	Events func([]PRChange)
	// transitions serialises reading a record's state and writing the new one,
	// so a sweep and a manual refresh cannot both see the same change.
	transitions sync.Mutex
	// Now is the clock; tests set a fake one.
	Now func() time.Time
	// sweeping keeps two sweeps from overlapping.
	sweeping sync.Mutex
	// views are the last answers of View, for linkMinGap.
	viewMu sync.Mutex
	views  map[string]viewed
	// reading holds the items a manual refresh is reading right now, so a second
	// request for one joins it instead of asking GitHub again.
	readingMu sync.Mutex
	reading   map[string]bool
	// rate is the last request budget GitHub reported; projectAsked is when
	// each project last had all its open items refreshed on request.
	rateMu       sync.Mutex
	rate         github.Rate
	projectAsked map[string]time.Time
	// files are the files of the PRs whose diff was asked for, for prFilesCacheFor.
	filesMu sync.Mutex
	files   map[string]prFilesEntry
	// followDue is when each thread's pending followUp reading is due.
	followMu  sync.Mutex
	followDue map[string]time.Time
}

// Refresh timing (see the design doc): an open item is read again after
// linkInterval, a failing one after linkInterval doubled per failure up to
// linkBackoffMax, and a tool-triggered read is skipped under linkMinGap.
const (
	LinkInterval   = 5 * time.Minute
	linkBackoffMax = time.Hour
	LinkMinGap     = 30 * time.Second
	// LinkManualGap is how soon after a read a person's refresh asks GitHub
	// again; linkProjectGap is the same for refreshing a whole project.
	LinkManualGap  = 30 * time.Second
	LinkProjectGap = time.Minute
	// RateFloor is the request budget (of GitHub's 5000 an hour) under which
	// no read is made until the window resets, the sweep's or a person's:
	// what is left is for the tools that write. rateLimitedFor is how long
	// an error that names the rate limit pauses reads when GitHub gave no reset.
	RateFloor      = 300
	RateLimitedFor = 10 * time.Minute
	LinkSweepMax   = 20
	LinkSweepEvery = time.Minute

	titleMax = 250
	bodyMax  = 60000
)

// NoteRate keeps the request budget of GitHub's latest answer.
func (l *Links) NoteRate(r github.Rate) {
	if r.ResetAt.IsZero() {
		return
	}
	l.rateMu.Lock()
	l.rate = r
	l.rateMu.Unlock()
}

// PausedUntil is when reads may resume, or zero when GitHub's budget is fine.
func (l *Links) PausedUntil() time.Time {
	l.rateMu.Lock()
	defer l.rateMu.Unlock()
	if l.rate.ResetAt.IsZero() || l.rate.Remaining >= RateFloor || !l.Now().Before(l.rate.ResetAt) {
		return time.Time{}
	}
	return l.rate.ResetAt
}

// NewLinks makes the tools' backend over gh.
func NewLinks(store *db.Store, gh github.Client, changed func(threadID string)) *Links {
	if gh == nil {
		gh = github.CLI{}
	}
	return &Links{store: store, gh: gh, changed: changed, Now: time.Now, views: map[string]viewed{}, reading: map[string]bool{}, projectAsked: map[string]time.Time{}, files: map[string]prFilesEntry{}, followDue: map[string]time.Time{}}
}

// linkContext is where a thread's call lands: decided from the thread, never
// from what the model said.
type linkContext struct {
	t    *db.Thread
	repo github.Repo
	// head is the branch the thread's work is on; empty outside a branch.
	head string
	// git is how a push reaches the repository; set by the calls that push.
	git github.Remote
}

// resolve finds the thread's GitHub repository (its origin) and branch.
func (l *Links) resolve(ctx context.Context, t *db.Thread) (*linkContext, error) {
	if t.Cwd == "" {
		return nil, errors.New("this thread has no working directory, so there is no repository to use")
	}
	repo, err := github.OriginRepo(ctx, t.Cwd)
	if err != nil {
		return nil, err
	}
	head := t.Branch
	if head == "" {
		head = gitcli.HeadBranch(ctx, t.Cwd)
	}
	return &linkContext{t: t, repo: repo, head: head}, nil
}

// remote is how the tools' git reaches the thread's repository: over https
// with the tools' credential, not over origin (see github.Remote).
func (l *Links) remote(ctx context.Context, repo github.Repo) (github.Remote, error) {
	auth, ok := l.gh.(github.Auth)
	if !ok {
		return github.Remote{}, github.ErrUnavailable
	}
	cred, err := auth.Credential(ctx, repo)
	if err != nil {
		return github.Remote{}, err
	}
	gr := github.Remote{Repo: repo, Cred: cred, URL: repo.URL() + ".git"}
	if u, ok := l.gh.(github.GitURLer); ok {
		gr.URL = u.GitURL(repo)
	}
	return gr, nil
}

// checkLength refuses text longer than max characters.
func checkLength(what, s string, max int) error {
	if len([]rune(s)) > max {
		return fmt.Errorf("%s is longer than %d characters", what, max)
	}
	return nil
}

// checkText is checkLength for text that must not be empty.
func checkText(what, s string, max int) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("%s is required", what)
	}
	return checkLength(what, s, max)
}

// Record writes what GitHub said about an item as the thread's link to it and
// tells open pages.
func (l *Links) Record(t *db.Thread, repo github.Repo, kind, role string, it github.Item) (*db.ThreadLink, error) {
	if cur, err := l.store.FindThreadLink(t.ID, repo.Slug(), it.Number); err == nil {
		keepMergeState(cur, &it)
	}
	link := db.ThreadLink{Kind: kind, Repo: repo.Slug(), Number: it.Number, Role: role}
	fillLink(&link, it, l.Now())
	stored, err := l.store.UpsertThreadLink(t.ID, link)
	if err != nil {
		return nil, err
	}
	l.publish(t.ID)
	return &stored, nil
}

// keepMergeState keeps the merge state of the record before when GitHub says
// unknown of a PR that is still open: it says so while it works mergeability
// out again (main moved, an edit), and a conflict that is still there would
// otherwise be entered again on the next reading (links_events.go).
func keepMergeState(before *db.ThreadLink, it *github.Item) {
	if it.State == db.LinkStateOpen && before.State == db.LinkStateOpen && (it.MergeState == "unknown" || it.MergeState == "") {
		it.MergeState = before.MergeState
	}
}

// fillLink sets what GitHub said about an item on its record, as read at now:
// everything a refresh brings, and nothing about whose it is.
func fillLink(k *db.ThreadLink, it github.Item, now time.Time) {
	k.State, k.Draft, k.CI, k.MergeState, k.Title = it.State, it.Draft, it.CI, it.MergeState, it.Title
	if it.Head != "" {
		k.Head, k.Base = it.Head, it.Base
	}
	k.Checks = it.Checks
	if it.URL != "" {
		k.URL = it.URL
	}
	k.RefreshedAt, k.AttemptedAt, k.Failures, k.LastError = now, now, 0, ""
}

func (l *Links) publish(threadID string) {
	if l.changed != nil {
		l.changed(threadID)
	}
}

// saved is the sentence a tool adds when GitHub did the work but the record
// could not be written: the action is not repeated.
func saved(err error) string {
	if err == nil {
		return ""
	}
	logrus.WithError(err).Warn("projects: cannot record a thread's GitHub link")
	return " (it could not be recorded in the thread's links)"
}

// CreateIssue opens an issue in the thread's repository.
func (l *Links) CreateIssue(ctx context.Context, t *db.Thread, title, body string) (string, error) {
	if err := checkText("title", title, titleMax); err != nil {
		return "", err
	}
	if err := checkLength("body", body, bodyMax); err != nil {
		return "", err
	}
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	if err := l.gate(ctx, t, gateCall{groups: []string{GitHubPublish}}, Approval{
		Tool:    l.ToolRule(ToolCreateIssue),
		Summary: fmt.Sprintf("Open an issue in %s: %q", lc.repo.Slug(), utils.Clip(strings.TrimSpace(title), 80)),
		Input:   map[string]any{"title": strings.TrimSpace(title), "body": utils.Clip(body, 500)},
	}); err != nil {
		return "", err
	}
	it, err := l.gh.CreateIssue(ctx, lc.repo, strings.TrimSpace(title), body)
	if err != nil {
		return "", err
	}
	_, rerr := l.Record(t, lc.repo, db.LinkIssue, db.LinkOpened, it)
	return fmt.Sprintf("opened issue #%d %s%s", it.Number, it.URL, saved(rerr)), nil
}

// Comment adds a comment to an issue or PR of the thread's repository.
func (l *Links) Comment(ctx context.Context, t *db.Thread, number int, body string) (string, error) {
	if number <= 0 {
		return "", errors.New("number is required")
	}
	if err := checkText("body", body, bodyMax); err != nil {
		return "", err
	}
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	// The issues API serves PRs too: look first, so the record has the right
	// kind. The comment goes only once this has been read in full, so a record
	// is never written from a partial reading.
	kind, it, err := l.Read(ctx, lc.repo, number)
	if err != nil {
		return "", err
	}
	if err := l.gate(ctx, t, gateCall{groups: []string{GitHubPublish}}, Approval{
		Tool:    l.ToolRule(ToolComment),
		Summary: fmt.Sprintf("Comment on %s #%d %q", kind, number, utils.Clip(it.Title, 80)),
		Input:   map[string]any{"number": number, "body": utils.Clip(body, 500)},
	}); err != nil {
		return "", err
	}
	commentURL, err := l.gh.Comment(ctx, lc.repo, number, body)
	if err != nil {
		return "", err
	}
	l.forgetView(t, number)
	_, rerr := l.recordAndTell(ctx, t, lc.repo, kind, db.LinkCommented, it)
	return fmt.Sprintf("commented on %s #%d %s%s", kind, number, commentURL, saved(rerr)), nil
}

// CreatePR pushes a branch of the thread's checkout and opens a PR from it. The
// head is the thread's own branch unless one is named: a thread may work on
// several branches (a stack), and base may be any branch on GitHub, including
// another stack branch. The push is a plain fast-forward one unless force is
// set, which is --force-with-lease (see pushBranch). What is beyond the
// thread's own say (another thread's branch, the default or a protected branch,
// a force on a branch it did not create or open a PR from) is put to the user,
// not refused. A force over commits this checkout has not seen is an error: the
// lease is never overridden.
func (l *Links) CreatePR(ctx context.Context, t *db.Thread, title, body, head, base string, draft, force bool) (string, error) {
	r, err := l.createPR(ctx, t, title, body, head, base, draft, true, force, nil, "")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if r.existed {
		fmt.Fprintf(&b, "PR #%d is already open for branch %s (the branch was pushed again, so it has your latest commits): %s", r.item.Number, r.head, r.item.URL)
		switch {
		case len(r.amended) > 0:
			fmt.Fprintf(&b, "; updated its %s", strings.Join(r.amended, ", "))
		case r.notEdited:
			b.WriteString("; its title, description and base were not edited, because this thread had not recorded it as its own (it is now: call create_pr or update again to change them)")
		}
	} else {
		fmt.Fprintf(&b, "opened PR #%d %s (%s → %s)", r.item.Number, r.item.URL, r.head, r.base)
	}
	b.WriteString(saved(r.recordErr))
	for _, n := range r.closed {
		fmt.Fprintf(&b, "\nPR #%d was closed on GitHub, so it is recorded as closed; this is a new PR for the branch.", n)
	}
	if r.rival != nil {
		fmt.Fprintf(&b, "\nPR #%d (%s → %s) is still open against the same base. If this one replaces it, close it with the close tool (the user is asked).", r.rival.Number, r.rival.Head, r.rival.Base)
	}
	return b.String(), nil
}

// MergeCommit merges a PR with a merge commit, keeping its commits. Only the
// thread's merge tool offers it: a stack whose lower PR is merged this way
// leaves the upper PR's history intact, where a squash needs a rebase.
const MergeCommit = "merge"

// MergeInput says how a thread's branch is merged on GitHub.
type MergeInput struct {
	// Method is MergeSquash, MergeCommit or MergeMergeRequest.
	Method string
	// Head is the local branch whose PR is merged; empty is the thread's own
	// branch. It follows create_pr's rules for a head.
	Head string
	// Message is the squash commit's message (its first line is the title);
	// empty leaves it to GitHub's default.
	Message string
	// Title and Body describe the PR when one has to be opened; empty means
	// the first line of Message, else the thread's title, and the thread's last
	// report (or its task).
	Title, Body string
}

// MergeOutcome is what Merge did to the thread's PR.
type MergeOutcome struct {
	Item github.Item
	// Existed is set when the PR was already open (its branch was pushed again).
	Existed bool
	// Merged is set when the PR was merged (squash or merge commit).
	Merged bool
}

// Merge publishes the thread's branch the way in.Method says, on GitHub: it
// pushes the branch and opens the PR (or finds the one that is open), and for
// MergeSquash it then squash-merges that PR. Nothing local changes. The merge
// is irreversible and is only ever made at a user's request: the thread's tool
// asks for approval on every call, and the Review dialog is the user's click.
func (l *Links) Merge(ctx context.Context, t *db.Thread, in MergeInput) (MergeOutcome, error) {
	if in.Method != MergeSquash && in.Method != MergeCommit && in.Method != MergeMergeRequest {
		return MergeOutcome{}, errors.New(`method must be "squash", "merge" or "merge_request"`)
	}
	if err := checkLength("message", in.Message, bodyMax); err != nil {
		return MergeOutcome{}, err
	}
	// A new PR is worded the way `gh pr create --fill` would: from the commits.
	title, body := strings.TrimSpace(in.Title), in.Body
	if title == "" {
		title, _, _ = strings.Cut(strings.TrimSpace(in.Message), "\n")
		title = strings.TrimSpace(title)
	}
	if title == "" && in.Head != "" && in.Head != t.Branch {
		title = in.Head
	}
	if title == "" {
		var filled string
		title, filled, _ = FillPR(ctx, t)
		if strings.TrimSpace(body) == "" {
			body = filled
		}
	}
	// One card for the push and the merge: the merge's group joins the push's.
	var also []string
	then := ""
	switch in.Method {
	case MergeSquash:
		also, then = []string{GitHubMerge}, ", then squash-merge its PR"
	case MergeCommit:
		also, then = []string{GitHubMerge}, ", then merge its PR with a merge commit"
	}
	r, err := l.createPR(ctx, t, title, body, in.Head, "", false, false, false, also, then)
	if err != nil {
		return MergeOutcome{}, err
	}
	out := MergeOutcome{Item: r.item, Existed: r.existed}
	if in.Method == MergeMergeRequest {
		return out, nil
	}
	if below := l.mergedBelow(ctx, t, r.repo, r.item); below != nil {
		into := OrBranch(below.Base)
		return out, fmt.Errorf("PR #%d (%s → %s) was not merged: its base %s is the branch of PR #%d, already merged into %s, so this merge would land in %s and never reach %s. Point it at %s first with update (number %d, base %s), then merge again. The branch was pushed; nothing was merged",
			r.item.Number, r.item.Head, r.item.Base, r.item.Base, below.Number, into, r.item.Base, into, into, r.item.Number, into)
	}
	sha, err := gitcli.Run(ctx, t.Cwd, "rev-parse", "refs/heads/"+r.head)
	if err != nil {
		return out, err
	}
	msgTitle, msgBody, _ := strings.Cut(strings.TrimSpace(in.Message), "\n")
	msgTitle, msgBody = strings.TrimSpace(msgTitle), strings.TrimSpace(msgBody)
	if msgTitle == "" && in.Method == MergeSquash {
		// As `gh pr merge --squash` words it: the PR's title and (#number), and
		// its description. A merge commit keeps GitHub's own wording.
		msgTitle, msgBody = fmt.Sprintf("%s (#%d)", r.item.Title, r.item.Number), strings.TrimSpace(r.item.Body)
	}
	if err := l.gh.MergePR(ctx, r.repo, r.item.Number, in.Method, sha, msgTitle, msgBody); err != nil {
		return out, fmt.Errorf("PR #%d (%s) is open but was not merged, and stays open: %w", r.item.Number, r.item.URL, err)
	}
	// The record says what GitHub says now; if that read fails the merge still happened.
	it, err := l.gh.Read(ctx, r.repo, r.item.Number)
	if err != nil || it.State != db.LinkStateMerged {
		it = r.item
		it.State, it.MergeState, it.CI = db.LinkStateMerged, "", ""
	}
	l.forgetView(t, it.Number)
	if _, rerr := l.recordAndTell(ctx, t, r.repo, db.LinkPR, db.LinkOpened, it); rerr != nil {
		logrus.WithError(rerr).Warn("projects: cannot record a merged PR")
	}
	out.Item, out.Merged = it, true
	return out, nil
}

// mergedBelow is the thread's PR whose head is pr's base when GitHub says it
// is merged: pr is the upper PR of a stack whose lower PR has gone in, and
// merging it as it is would put it into that dead branch instead of the
// lower PR's base (the incident behind this check). nil when pr's base is
// not such a branch, or GitHub cannot say.
func (l *Links) mergedBelow(ctx context.Context, t *db.Thread, repo github.Repo, pr github.Item) *github.Item {
	if pr.Base == "" {
		return nil
	}
	links, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil
	}
	for _, k := range links {
		if k.Kind != db.LinkPR || k.Head != pr.Base || k.Number == pr.Number || k.Repo != repo.Slug() {
			continue
		}
		it := github.Item{Number: k.Number, Head: k.Head, Base: k.Base, State: k.State}
		if k.State != db.LinkStateMerged {
			read, err := l.gh.Read(ctx, repo, k.Number)
			if err != nil || read.State != db.LinkStateMerged {
				continue
			}
			it = read
		}
		return &it
	}
	return nil
}

// prResult is what createPR did: the PR, whether it was already open, and the
// branches it joins.
type prResult struct {
	item       github.Item
	existed    bool
	repo       github.Repo
	head, base string
	// recordErr is why the thread's link to the PR could not be written.
	recordErr error
	// amended are the fields of an already open PR that were changed to what
	// the call said (title, description, base); notEdited is set when the call
	// asked for edits but the PR is not one this thread has recorded as its own.
	amended   []string
	notEdited bool
	// closed are the thread's records for this branch that GitHub no longer
	// has open; rival is another open PR of the thread against the same base.
	closed []int
	rival  *db.ThreadLink
}

// createPR pushes the branch and opens its PR, or finds the one that is open.
// With amend set, the open PR is put right to what title, body and base say
// (only for a PR the thread has recorded as its own, and only the fields given
// that differ); Merge passes it unset, as its title is only a default.
func (l *Links) createPR(ctx context.Context, t *db.Thread, title, body, head, base string, draft, amend, force bool, also []string, then string) (prResult, error) {
	if err := checkText("title", title, titleMax); err != nil {
		return prResult{}, err
	}
	if err := checkLength("body", body, bodyMax); err != nil {
		return prResult{}, err
	}
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return prResult{}, err
	}
	own := lc.head
	if head = strings.TrimSpace(head); head != "" {
		if err := gitcli.CheckBranchName(ctx, t.Cwd, head); err != nil {
			return prResult{}, err
		}
		if !gitcli.BranchExists(ctx, t.Cwd, head) {
			return prResult{}, fmt.Errorf("there is no local branch %s in this checkout: create_pr pushes a local branch (commit your work to one first)", head)
		}
		lc.head = head
	}
	// gc is what the project's settings say about this call: its groups, and
	// what makes it never automatic.
	gc := gateCall{groups: append([]string{GitHubPublish}, also...)}
	var why []string
	if lc.head != "" && lc.head != own {
		other, err := l.anothersBranch(t, lc)
		if err != nil {
			return prResult{}, err
		}
		if other != nil {
			gc.groups = append(gc.groups, GitHubOthers)
			why = append(why, fmt.Sprintf("branch %s belongs to another thread (%q)", lc.head, other.Title))
		}
	}
	if lc.head == "" {
		return prResult{}, errors.New("this thread is not on a branch (detached HEAD or no repository): commit your work to a branch first")
	}
	if lc.git, err = l.remote(ctx, lc.repo); err != nil {
		return prResult{}, err
	}
	def, err := l.gh.DefaultBranch(ctx, lc.repo)
	if err != nil {
		return prResult{}, err
	}
	base = strings.TrimSpace(base)
	asked := base
	if base == "" && (head == "" || head == own) {
		base = t.BaseBranch
	}
	if base == "" {
		base = def
	}
	if lc.head == base {
		return prResult{}, fmt.Errorf("branch %s is the base of its own PR: a PR comes from a branch other than its base", lc.head)
	}
	if lc.head == def {
		gc.never = append(gc.never, fmt.Sprintf("branch %s is the repository's default branch", lc.head))
	}
	if protected, err := l.gh.Protected(ctx, lc.repo, lc.head); err != nil {
		return prResult{}, err
	} else if protected {
		gc.never = append(gc.never, fmt.Sprintf("branch %s is protected on GitHub", lc.head))
	}
	if bad := gitcli.CheckBranchName(ctx, t.Cwd, base); bad != nil {
		return prResult{}, bad
	}
	if force {
		if ok, err := l.mayForce(t, lc); err != nil {
			return prResult{}, err
		} else if ok {
			gc.groups = append(gc.groups, GitHubRewrite)
		} else {
			gc.never = append(gc.never, fmt.Sprintf("a force push of branch %s, which this thread neither created nor opened a PR from", lc.head))
		}
	}
	// The one gate before the first push: everything that could be refused
	// outright has been checked by now, so the user is asked about a call that
	// would otherwise go through.
	push := &pusher{l: l, t: t, git: lc.git, branch: lc.head, force: force, gc: gc, why: why, then: then, base: base, title: title}
	existing, err := l.gh.OpenPR(ctx, lc.repo, lc.head)
	if err != nil {
		return prResult{}, err
	}
	if existing != nil {
		return l.openPR(ctx, t, lc, *existing, title, body, asked, amend, push)
	}
	// GitHub has no open PR for the branch: a record that says there is one is
	// out of date (its PR was closed or merged), and would be mistaken for the
	// new PR's twin.
	closed := l.settleClosed(ctx, t, lc.repo, lc.head)
	// Before anything is pushed: a base that GitHub does not have fails the PR
	// after its head is already published, and this call never pushes the base.
	if !onOrigin(ctx, t.Cwd, lc.git, base) {
		return prResult{}, fmt.Errorf("base branch %s is not on GitHub: open its PR with create_pr first (that pushes it), or choose a base that is", base)
	}
	if n, ok := commitsAhead(ctx, t.Cwd, base, lc.head); ok && n == 0 {
		return prResult{}, fmt.Errorf("branch %s has no commit beyond %s: commit your work first", lc.head, base)
	}
	if err := push.run(ctx); err != nil {
		return prResult{}, err
	}
	it, err := l.gh.CreatePR(ctx, lc.repo, strings.TrimSpace(title), body, lc.head, base, draft)
	if err != nil {
		return prResult{}, fmt.Errorf("the branch %s was pushed but the PR was not created: %w", lc.head, err)
	}
	_, rerr := l.Record(t, lc.repo, db.LinkPR, db.LinkOpened, it)
	return prResult{item: it, repo: lc.repo, head: lc.head, base: base, recordErr: rerr, closed: closed, rival: l.rivalOf(t, lc.repo, it)}, nil
}

// openPR is createPR when the branch already has an open PR: the branch is
// pushed again (the PR is its branch) and, when the call asks for it, the PR is
// put right: the fields that differ from what the call said (a base only when
// one was named) are edited, all before anything is pushed if one is refused.
func (l *Links) openPR(ctx context.Context, t *db.Thread, lc *linkContext, existing github.Item, title, body, base string, amend bool, push *pusher) (prResult, error) {
	r := prResult{item: existing, existed: true, repo: lc.repo, head: lc.head, base: existing.Base}
	own, err := l.store.FindThreadLink(t.ID, lc.repo.Slug(), existing.Number)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return prResult{}, err
	}
	mine := own != nil && own.Role == db.LinkOpened
	var newTitle, newBody, newBase *string
	if amend && mine {
		if s := strings.TrimSpace(title); s != existing.Title {
			newTitle = &s
		}
		if body != "" && !sameText(body, existing.Body) {
			newBody = &body
		}
		if base != "" && base != existing.Base {
			if base == lc.head {
				return prResult{}, fmt.Errorf("branch %s cannot be the base of its own PR", base)
			}
			if bad := gitcli.CheckBranchName(ctx, t.Cwd, base); bad != nil {
				return prResult{}, bad
			}
			if !onOrigin(ctx, t.Cwd, lc.git, base) {
				return prResult{}, fmt.Errorf("base branch %s is not on GitHub: open its PR with create_pr first (that pushes it), or choose a base that is", base)
			}
			newBase = &base
		}
	}
	// Publish what the thread has done since: the PR is its branch.
	if err := push.run(ctx); err != nil {
		return prResult{}, err
	}
	if newTitle != nil || newBody != nil || newBase != nil {
		it, err := l.gh.UpdatePR(ctx, lc.repo, existing.Number, newTitle, newBody, newBase)
		if err != nil {
			return prResult{}, fmt.Errorf("the branch %s was pushed but PR #%d was not edited: %w", lc.head, existing.Number, err)
		}
		// The edit's answer has no CI and no settled mergeability: keep the last reading.
		if own != nil {
			it.CI, it.Checks = own.CI, own.Checks
			if it.MergeState == "unknown" || it.MergeState == "" {
				it.MergeState = own.MergeState
			}
		}
		l.forgetView(t, it.Number)
		r.item, r.base = it, it.Base
		for _, f := range []struct {
			set  bool
			name string
		}{{newTitle != nil, "title"}, {newBody != nil, "description"}, {newBase != nil, "base"}} {
			if f.set {
				r.amended = append(r.amended, f.name)
			}
		}
	}
	r.notEdited = amend && !mine
	_, r.recordErr = l.Record(t, lc.repo, db.LinkPR, db.LinkOpened, r.item)
	return r, nil
}

// sameText is whether two descriptions read the same: GitHub stores a body
// with CRLF line ends and may trim it, which is not a change.
func sameText(a, b string) bool {
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return norm(a) == norm(b)
}

// settleClosed corrects the thread's records of PRs from branch that say open
// though GitHub has no open PR for it: each is read again (merged or closed as
// GitHub says) and, if GitHub cannot be read, marked closed, as it cannot be
// open. It returns the numbers of the records that changed.
func (l *Links) settleClosed(ctx context.Context, t *db.Thread, repo github.Repo, branch string) []int {
	links, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil
	}
	var changed []int
	for _, k := range links {
		if k.Repo != repo.Slug() || k.Kind != db.LinkPR || k.Head != branch || k.State != db.LinkStateOpen {
			continue
		}
		_, it, err := l.Read(ctx, repo, k.Number)
		var rerr error
		if err != nil || it.State == db.LinkStateOpen {
			// An open reading against OpenPR's answer is GitHub catching up, not a
			// reason to keep the record open: it is closed here and a refresh corrects it.
			// That is a guess, not GitHub's word, so nobody is told of it.
			it = github.Item{Number: k.Number, URL: k.URL, Title: k.Title, Head: k.Head, Base: k.Base, State: db.LinkStateClosed, IsPR: true}
			_, rerr = l.Record(t, repo, db.LinkPR, k.Role, it)
		} else {
			_, rerr = l.recordAndTell(ctx, t, repo, db.LinkPR, k.Role, it)
		}
		if rerr != nil {
			logrus.WithError(rerr).Warn("projects: cannot record a closed PR")
			continue
		}
		l.forgetView(t, k.Number)
		changed = append(changed, k.Number)
	}
	return changed
}

// rivalOf is another open PR the thread opened against the same base as the new
// PR it, from a different branch: the usual look of a PR opened from the wrong
// branch and opened again from the right one. A stack's PRs have other bases.
func (l *Links) rivalOf(t *db.Thread, repo github.Repo, it github.Item) *db.ThreadLink {
	links, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil
	}
	for _, k := range links {
		if k.Repo == repo.Slug() && k.Kind == db.LinkPR && k.Role == db.LinkOpened && k.State == db.LinkStateOpen &&
			k.Number != it.Number && k.Base == it.Base && k.Head != it.Head {
			return &k
		}
	}
	return nil
}

// holdsHead is whether links has a PR from branch head in repo.
func holdsHead(links []db.ThreadLink, repo, head string) bool {
	for _, k := range links {
		if k.Kind == db.LinkPR && k.Repo == repo && k.Head == head {
			return true
		}
	}
	return false
}

// anothersBranch is the thread that owns head when it is not this one, else
// nil: a thread that was started on it, or one that opened a PR from it (a stack
// branch) unless this thread has a PR from it too. Every worktree of a
// repository sees every local branch, so the checkout alone does not tell whose
// a branch is.
func (l *Links) anothersBranch(t *db.Thread, lc *linkContext) (*db.Thread, error) {
	if t.RepoPath != "" {
		other, err := l.store.OtherThreadOnBranch(t.RepoPath, lc.head, t.ID)
		if err == nil {
			return other, nil
		} else if !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
	}
	mine, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil, err
	}
	if holdsHead(mine, lc.repo.Slug(), lc.head) {
		return nil, nil
	}
	linked, err := l.store.LinkedThreads()
	if err != nil {
		return nil, err
	}
	for _, o := range linked {
		if o.ID != t.ID && holdsHead(o.Links, lc.repo.Slug(), lc.head) {
			return l.store.GetThread(o.ID)
		}
	}
	return nil, nil
}

// mayForce is whether the thread may force-push the head on its own: it created
// it (its own branch) or opened a PR from it. A branch merely found in the
// checkout is not the thread's to rewrite without the user's say.
func (l *Links) mayForce(t *db.Thread, lc *linkContext) (bool, error) {
	if lc.head == t.Branch {
		return true, nil
	}
	mine, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return false, err
	}
	for _, k := range mine {
		if k.Kind == db.LinkPR && k.Role == db.LinkOpened && k.Repo == lc.repo.Slug() && k.Head == lc.head {
			return true, nil
		}
	}
	return false, nil
}

// pusher is the push of one head for one create_pr call: it asks the user once
// when needs says the call is beyond the thread's own work, then pushes.
type pusher struct {
	l      *Links
	t      *db.Thread
	git    github.Remote
	branch string
	force  bool
	// gc is the call's gate, why what the card adds to it, then what the call
	// does after the push (a merge).
	gc          gateCall
	why         []string
	then        string
	base, title string
}

func (p *pusher) run(ctx context.Context) error {
	verb, tool := "Push", ToolCreatePR
	if p.force {
		verb = "Force-push (--force-with-lease)"
	}
	if p.then != "" {
		tool = ToolMerge
	}
	slug := ""
	if lc, err := p.l.resolve(ctx, p.t); err == nil {
		slug = lc.repo.Slug()
	}
	if err := p.l.gate(ctx, p.t, p.gc, Approval{
		Tool:    p.l.ToolRule(tool),
		Summary: fmt.Sprintf("%s branch %s to GitHub and open or update its PR (base %s)%s", verb, p.branch, p.base, p.then),
		Reason:  strings.Join(p.why, "; "),
		Input:   map[string]any{"head": p.branch, "base": p.base, "force": p.force, "title": p.title},
		Key:     fmt.Sprintf("%s\x00%s\x00%s\x00force=%t", tool, slug, p.branch, p.force),
	}); err != nil {
		return err
	}
	if !p.force {
		return pushBranch(ctx, p.t.Cwd, p.git, p.branch, nil)
	}
	seen := trackedOrigin(ctx, p.t.Cwd, p.branch)
	return pushBranch(ctx, p.t.Cwd, p.git, p.branch, &seen)
}

// trackedOrigin is the commit this checkout last saw on origin's branch (its
// remote-tracking ref); empty when it never saw one.
func trackedOrigin(ctx context.Context, dir, branch string) string {
	out, _ := gitcli.Run(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch)
	return strings.TrimSpace(out)
}

// lsRemote is what GitHub says about the branch ("<sha>\trefs/heads/<b>"),
// asked the push's way; empty when it has none or cannot be reached.
func lsRemote(ctx context.Context, dir string, gr github.Remote, branch string) string {
	out, _ := gr.Run(ctx, dir, time.Minute, "ls-remote", "--heads", gr.URL, "refs/heads/"+branch)
	return out
}

// onOrigin is whether GitHub has the branch (asked of the repository itself,
// the way the push goes). A repository that cannot be reached counts as having
// it: the push or GitHub then says what is wrong.
func onOrigin(ctx context.Context, dir string, gr github.Remote, branch string) bool {
	out, err := gr.Run(ctx, dir, time.Minute, "ls-remote", "--heads", gr.URL, "refs/heads/"+branch)
	return err != nil || out != ""
}

// Update changes the title and description of an issue, or the title,
// description and base of a PR. One the thread opened is edited as asked; any
// other is put to the user first, who sees the change on the card. It cannot
// close or merge anything.
func (l *Links) Update(ctx context.Context, t *db.Thread, number int, title, body, base *string) (string, error) {
	if title == nil && body == nil && base == nil {
		return "", errors.New("nothing to change: pass title, body or base")
	}
	if title != nil {
		if err := checkText("title", *title, titleMax); err != nil {
			return "", err
		}
		s := strings.TrimSpace(*title)
		title = &s
	}
	if body != nil {
		if err := checkLength("body", *body, bodyMax); err != nil {
			return "", err
		}
	}
	if base != nil {
		s := strings.TrimSpace(*base)
		if s == "" {
			return "", errors.New("base is empty")
		}
		base = &s
	}
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	var what []string
	if title != nil {
		what = append(what, "title")
	}
	if body != nil {
		what = append(what, "description")
	}
	if base != nil {
		what = append(what, "base")
	}
	shown := map[string]any{"number": number}
	for k, v := range map[string]*string{"title": title, "body": body, "base": base} {
		if v != nil {
			shown[k] = utils.Clip(*v, 500)
		}
	}
	link, role, err := l.editTarget(ctx, t, lc, number, what, shown)
	if err != nil {
		return "", err
	}
	if base != nil && link.Kind != db.LinkPR {
		return "", fmt.Errorf("#%d is an issue: base only applies to a PR", link.Number)
	}
	if link.State != db.LinkStateOpen {
		if link.Kind == db.LinkPR {
			return "", fmt.Errorf("PR #%d is %s: only an open one can be edited. To carry on from its branch, commit and call create_pr: it opens a new PR for the branch", link.Number, link.State)
		}
		return "", fmt.Errorf("%s #%d is %s: only an open one can be edited", link.Kind, link.Number, link.State)
	}
	var it github.Item
	if link.Kind == db.LinkIssue {
		it, err = l.gh.UpdateIssue(ctx, lc.repo, link.Number, title, body)
	} else {
		if base != nil {
			if bad := gitcli.CheckBranchName(ctx, t.Cwd, *base); bad != nil {
				return "", bad
			}
		}
		it, err = l.gh.UpdatePR(ctx, lc.repo, link.Number, title, body, base)
		// The edit's answer has no CI, and GitHub has not worked out the
		// mergeability yet: keep the last reading of both.
		it.CI, it.Checks = link.CI, link.Checks
		if it.MergeState == "unknown" || it.MergeState == "" {
			it.MergeState = link.MergeState
		}
	}
	if err != nil {
		return "", err
	}
	l.forgetView(t, link.Number)
	_, rerr := l.recordAndTell(ctx, t, lc.repo, link.Kind, role, it)
	return fmt.Sprintf("updated %s #%d %s (%s)%s", link.Kind, it.Number, it.URL, strings.Join(what, ", "), saved(rerr)), nil
}

// Close closes an issue or PR of the thread's repository, after the user
// approves this one call on a card that says who opened it: this thread,
// another thread of Projects, or someone on GitHub. Closing is outward-facing,
// so the card is the gate whoever opened the item, and it is asked by the tool
// itself because a permission rule cannot show the item. A merged or already
// closed one is left as it is. Nothing is merged and no branch is deleted.
func (l *Links) Close(ctx context.Context, t *db.Thread, number int) (string, error) {
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	slug := lc.repo.Slug()
	if number <= 0 {
		link, err := l.ownItem(t, slug, 0, true)
		if err != nil {
			return "", err
		}
		number = link.Number
	}
	own, err := l.store.FindThreadLink(t.ID, slug, number)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	role := db.LinkCommented
	if own != nil && own.Role == db.LinkOpened {
		role = db.LinkOpened
	}
	// Read first: the record may be stale, a merged PR must not be recorded as
	// closed, and the card shows the title and who opened it.
	kind, cur, err := l.Read(ctx, lc.repo, number)
	if err != nil {
		return "", err
	}
	if cur.State != db.LinkStateOpen {
		var rerr error
		if own != nil {
			l.forgetView(t, number)
			_, rerr = l.recordAndTell(ctx, t, lc.repo, kind, own.Role, cur)
		}
		return fmt.Sprintf("%s #%d is already %s, nothing to do: %s%s", kind, cur.Number, cur.State, cur.URL, saved(rerr)), nil
	}
	opener := l.openerOf(t, role, slug, number, cur)
	if err := l.gate(ctx, t, gateCall{groups: []string{GitHubClose}}, Approval{
		Tool:    l.ToolRule(ToolClose),
		Summary: fmt.Sprintf("Close %s #%d %q, opened by %s", kind, number, utils.Clip(cur.Title, 80), opener),
		Reason:  fmt.Sprintf("closing %s #%d on GitHub is the user's call (opened by %s)", kind, number, opener),
		Input:   map[string]any{"number": number, "title": cur.Title, "url": cur.URL, "opened_by": opener},
	}); err != nil {
		return "", err
	}
	it, err := l.gh.Close(ctx, lc.repo, number)
	if err != nil {
		return "", err
	}
	if it.State == "" || it.State == db.LinkStateOpen {
		return "", fmt.Errorf("GitHub did not close %s #%d", kind, number)
	}
	// The answer is the issues API's: no branches, checks or mergeability.
	it.IsPR, it.Draft, it.Head, it.Base, it.CI, it.Checks, it.MergeState = cur.IsPR, cur.Draft, cur.Head, cur.Base, cur.CI, cur.Checks, ""
	l.forgetView(t, number)
	_, rerr := l.recordAndTell(ctx, t, lc.repo, kind, role, it)
	return fmt.Sprintf("closed %s #%d (opened by %s; not merged, no branch deleted): %s%s", kind, it.Number, opener, it.URL, saved(rerr)), nil
}

// recordAndTell records it on thread t, like record, and delivers the change
// when it moved a PR the thread opened from open to merged or closed (see
// links_events.go): the merge, close, comment and update tools write the record
// themselves, not through a reading, and may be the first to see a merge made
// on GitHub. Conflicts are left to readings. The user's own Merge dialog
// (byUser) is recorded only.
func (l *Links) recordAndTell(ctx context.Context, t *db.Thread, repo github.Repo, kind, role string, it github.Item) (*db.ThreadLink, error) {
	l.transitions.Lock()
	prev, _ := l.store.FindThreadLink(t.ID, repo.Slug(), it.Number)
	rec, err := l.Record(t, repo, kind, role, it)
	l.transitions.Unlock()
	if err != nil || prev == nil || isByUser(ctx) {
		return rec, err
	}
	if ch := changeOf(t.ID, *prev, rec); ch != nil && (ch.Kind == EventPRMerged || ch.Kind == EventPRClosed) {
		l.deliver(ch)
	}
	return rec, err
}

// openerOf says who opened item number of repo, for the card: this thread,
// another thread (by title) when one has it recorded as opened, else its
// GitHub author.
func (l *Links) openerOf(t *db.Thread, role, repo string, number int, it github.Item) string {
	if role == db.LinkOpened {
		return "this thread"
	}
	if linked, err := l.store.LinkedThreads(); err == nil {
		for _, o := range linked {
			if o.ID == t.ID {
				continue
			}
			for _, k := range o.Links {
				if k.Repo == repo && k.Number == number && k.Role == db.LinkOpened {
					if ot, err := l.store.GetThread(o.ID); err == nil {
						return fmt.Sprintf("another thread, %q", utils.Clip(ot.Title, 60))
					}
					return "another thread"
				}
			}
		}
	}
	if it.Author != "" {
		return "@" + it.Author + " on GitHub, not a thread"
	}
	return "someone on GitHub, not a thread"
}

// gateOwnEdit is the gate of an edit of what the thread opened.
func (l *Links) gateOwnEdit(ctx context.Context, t *db.Thread, link *db.ThreadLink, what []string, input map[string]any) error {
	return l.gate(ctx, t, gateCall{groups: []string{GitHubPublish}}, Approval{
		Tool:    l.ToolRule(ToolUpdate),
		Summary: fmt.Sprintf("Edit the %s of %s #%d %q", strings.Join(what, ", "), link.Kind, link.Number, utils.Clip(link.Title, 80)),
		Input:   input,
	})
}

// editTarget is the item an edit means and the role the thread's record of it
// gets. One the thread opened needs nothing more. Any other (not recorded, or
// one the thread only commented on) is read, shown to the user with what is to
// change, and edited only if they allow it; it is recorded as touched, not
// opened, so the next edit asks again unless they allowed it for the thread.
func (l *Links) editTarget(ctx context.Context, t *db.Thread, lc *linkContext, number int, what []string, input map[string]any) (*db.ThreadLink, string, error) {
	slug := lc.repo.Slug()
	if number <= 0 {
		link, err := l.ownItem(t, slug, 0, true)
		if err != nil {
			return nil, "", err
		}
		return link, db.LinkOpened, l.gateOwnEdit(ctx, t, link, what, input)
	}
	link, err := l.store.FindThreadLink(t.ID, slug, number)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, "", err
	}
	if err == nil && link.Role == db.LinkOpened {
		return link, db.LinkOpened, l.gateOwnEdit(ctx, t, link, what, input)
	}
	kind, it, err := l.Read(ctx, lc.repo, number)
	if err != nil {
		return nil, "", err
	}
	if err := l.gate(ctx, t, gateCall{groups: []string{GitHubOthers}}, Approval{
		Tool:    l.ToolRule(ToolUpdate),
		Summary: fmt.Sprintf("Edit the %s of %s #%d %q, which this thread did not open", strings.Join(what, ", "), kind, number, utils.Clip(it.Title, 80)),
		Reason:  fmt.Sprintf("%s #%d was not opened by this thread", kind, number),
		Input:   input,
		Key:     fmt.Sprintf("%s\x00%s\x00%d", ToolUpdate, slug, number),
	}); err != nil {
		return nil, "", err
	}
	fresh := &db.ThreadLink{Kind: kind, Repo: slug, Number: number, Role: db.LinkCommented}
	fillLink(fresh, it, l.Now())
	return fresh, db.LinkCommented, nil
}

// ownItem is the link a call means: the numbered one, or, with no number, the
// thread's only PR. With mustOpen set it has to be one the thread opened.
func (l *Links) ownItem(t *db.Thread, repo string, number int, mustOpen bool) (*db.ThreadLink, error) {
	if number > 0 {
		link, err := l.store.FindThreadLink(t.ID, repo, number)
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("#%d is not one of this thread's issues or PRs", number)
		}
		if err != nil {
			return nil, err
		}
		if mustOpen && link.Role != db.LinkOpened {
			return nil, fmt.Errorf("#%d was not opened by this thread, so it cannot be edited here (you may comment on it)", number)
		}
		return link, nil
	}
	links, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil, err
	}
	var prs []db.ThreadLink
	for _, k := range links {
		if k.Repo == repo && k.Kind == db.LinkPR && (!mustOpen || k.Role == db.LinkOpened) {
			prs = append(prs, k)
		}
	}
	switch len(prs) {
	case 0:
		return nil, errors.New("this thread has no PR: open one with create_pr, or pass number")
	case 1:
		return &prs[0], nil
	}
	var open []db.ThreadLink
	for _, k := range prs {
		if k.State == db.LinkStateOpen {
			open = append(open, k)
		}
	}
	if len(open) == 1 {
		return &open[0], nil
	}
	var nums []string
	for _, k := range prs {
		n := "#" + strconv.Itoa(k.Number)
		if k.Head != "" {
			n += " (" + k.Head + " → " + k.Base + ")"
		}
		nums = append(nums, n)
	}
	return nil, fmt.Errorf("this thread has several PRs (%s): pass number", strings.Join(nums, ", "))
}

// viewed is a reading View answered with, kept for linkMinGap so a model that
// polls does not become a request to GitHub each time.
type viewed struct {
	at   time.Time
	text string
}

func viewKey(t *db.Thread, number int) string { return t.ID + "#" + strconv.Itoa(number) }

func (l *Links) forgetView(t *db.Thread, number int) {
	l.viewMu.Lock()
	defer l.viewMu.Unlock()
	delete(l.views, viewKey(t, number))
}

// viewBodyMax is how much of an item's description View hands back.
const viewBodyMax = 2000

// View reads an issue or PR of the thread's repository: where it stands, and
// for an open PR its checks and mergeability. An item the thread has a link to
// also has its record brought up to date; any other is only read, never
// recorded. The text is third-party content and comes wrapped as such.
func (l *Links) View(ctx context.Context, t *db.Thread, number int) (string, error) {
	if text, ok := l.viewedRecently(t, number); ok {
		return text, nil
	}
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	slug := lc.repo.Slug()
	var link *db.ThreadLink
	if number <= 0 {
		if link, err = l.ownItem(t, slug, 0, false); err != nil {
			return "", err
		}
		number = link.Number
		if text, ok := l.viewedRecently(t, number); ok {
			return text, nil
		}
	} else if link, err = l.store.FindThreadLink(t.ID, slug, number); errors.Is(err, db.ErrNotFound) {
		link = nil // an item the thread has not touched: read, never recorded
	} else if err != nil {
		return "", err
	}
	kind, it, err := l.Read(ctx, lc.repo, number)
	if err != nil {
		return "", err
	}
	if link != nil {
		ch, err := l.ApplyReading(t.ID, link, it)
		if err != nil {
			logrus.WithError(err).Warn("projects: cannot save a link's reading")
		}
		l.deliver(ch)
	}
	text := describeItem(kind, it)
	l.viewMu.Lock()
	if len(l.views) > 200 {
		l.views = map[string]viewed{}
	}
	l.views[viewKey(t, number)] = viewed{at: l.Now(), text: text}
	l.viewMu.Unlock()
	return text, nil
}

// viewedRecently is View's last answer for the item when it is under linkMinGap
// old. It is asked before anything is resolved, so a polling model costs no
// process at all.
func (l *Links) viewedRecently(t *db.Thread, number int) (string, bool) {
	if number <= 0 {
		return "", false
	}
	l.viewMu.Lock()
	defer l.viewMu.Unlock()
	c, ok := l.views[viewKey(t, number)]
	return c.text, ok && l.Now().Sub(c.at) < LinkMinGap
}

// Read is an issue or PR in full, and which it is: one request to GitHub
// whatever the kind. Every answer also says how much of the request budget is
// left; a failure that names the rate limit counts as having none.
func (l *Links) Read(ctx context.Context, repo github.Repo, number int) (string, github.Item, error) {
	it, err := l.gh.Read(ctx, repo, number)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "rate limit") {
			l.NoteRate(github.Rate{Remaining: 0, ResetAt: l.Now().Add(RateLimitedFor)})
		}
		return "", github.Item{}, err
	}
	l.NoteRate(it.Rate)
	if it.IsPR {
		return db.LinkPR, it, nil
	}
	return db.LinkIssue, it, nil
}

// describeItem is the answer of view.
func describeItem(kind string, it github.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s #%d %q %s\nstate: %s", kind, it.Number, it.Title, it.URL, it.State)
	if it.Draft {
		b.WriteString(" (draft)")
	}
	if kind == db.LinkPR && it.State == db.LinkStateOpen {
		fmt.Fprintf(&b, "\nchecks: %s\nmergeable: %s", OrUnread(it.CI), OrUnread(it.MergeState))
	}
	if body := strings.TrimSpace(it.Body); body != "" {
		b.WriteString("\n\n" + utils.Clip(body, viewBodyMax))
	}
	return b.String()
}

// refresh reads one record from GitHub. A failure keeps the last good reading,
// and counts toward its back-off.
func (l *Links) refresh(ctx context.Context, threadID string, k *db.ThreadLink) (*PRChange, error) {
	repo, err := RepoOfLink(k)
	if err != nil {
		return nil, err
	}
	_, it, err := l.Read(ctx, repo, k.Number)
	if err != nil {
		k.AttemptedAt = l.Now()
		k.Failures++
		k.LastError = github.Redact(err.Error())
		if serr := l.store.SaveThreadLinkReading(threadID, *k); serr != nil {
			logrus.WithError(serr).Warn("projects: cannot save a link's refresh failure")
		}
		if k.Failures == 1 {
			// The card shows "could not refresh" from now on.
			l.publish(threadID)
		}
		return nil, err
	}
	return l.ApplyReading(threadID, k, it)
}

// ApplyReading stores what GitHub just said about a linked item and tells open
// pages when it changed anything they show. It returns the change when a PR
// the thread opened was merged or closed, or entered or left conflicts: the
// caller delivers it.
func (l *Links) ApplyReading(threadID string, k *db.ThreadLink, it github.Item) (*PRChange, error) {
	l.transitions.Lock()
	defer l.transitions.Unlock()
	// What the store says, not the caller's copy: it may have been read since.
	before := *k
	if cur, err := l.store.FindThreadLink(threadID, k.Repo, k.Number); err == nil {
		before, k.Role = *cur, cur.Role
		k.ConflictsToldAt = cur.ConflictsToldAt
	}
	// A merge is final: a reading that says otherwise was taken before it (a
	// sweep racing the merge tool) and would bring the record back to open, to
	// be "merged" a second time by the next reading.
	if before.State == db.LinkStateMerged && it.State != db.LinkStateMerged {
		return nil, nil
	}
	keepMergeState(&before, &it)
	changed := k.State != it.State || k.Draft != it.Draft || k.CI != it.CI || k.MergeState != it.MergeState || k.Title != it.Title || (it.Head != "" && (k.Head != it.Head || k.Base != it.Base)) || k.LastError != ""
	fillLink(k, it, l.Now())
	if err := l.store.SaveThreadLinkReading(threadID, *k); err != nil {
		return nil, err
	}
	if changed {
		l.publish(threadID)
	}
	ch := changeOf(threadID, before, k)
	l.capConflicts(ch)
	return ch, nil
}

// due is when an open record may be read again.
func due(k *db.ThreadLink) time.Time {
	wait := LinkInterval
	for i := 0; i < k.Failures && wait < linkBackoffMax; i++ {
		wait *= 2
	}
	if wait > linkBackoffMax {
		wait = linkBackoffMax
	}
	// Ticks come at whole intervals and the last try finished a moment after
	// its tick: a little slack keeps every wait from slipping by one tick.
	return k.AttemptedAt.Add(wait - LinkSweepEvery/4)
}

// Sweep refreshes the open records that are due, a few at a time. Closed and
// merged records are never read again.
func (l *Links) Sweep(ctx context.Context) {
	if !l.sweeping.TryLock() {
		return
	}
	defer l.sweeping.Unlock()
	if until := l.PausedUntil(); !until.IsZero() {
		logrus.Debug("projects: GitHub's request budget is low; link refresh waits until ", until)
		return
	}
	threads, err := l.store.LinkedThreads()
	if err != nil {
		logrus.WithError(err).Warn("projects: cannot list linked threads")
		return
	}
	type pending struct {
		threadID string
		link     db.ThreadLink
	}
	var open []pending
	for _, th := range threads {
		for _, k := range th.Links {
			if k.State == db.LinkStateOpen {
				open = append(open, pending{th.ID, k})
			}
		}
	}
	// What the sweep saw merged or closed goes out together when it ends.
	var changes []*PRChange
	defer func() { l.deliver(changes...) }()
	// The ones read longest ago go first when the cap leaves some for later.
	sort.SliceStable(open, func(i, j int) bool { return open[i].link.RefreshedAt.Before(open[j].link.RefreshedAt) })
	now := l.Now()
	done := 0
	for i := range open {
		if ctx.Err() != nil || done >= LinkSweepMax {
			return
		}
		if now.Before(due(&open[i].link)) {
			continue
		}
		done++
		ch, err := l.refresh(ctx, open[i].threadID, &open[i].link)
		changes = append(changes, ch)
		if err != nil {
			logrus.WithField("link", fmt.Sprintf("%s#%d", open[i].link.Repo, open[i].link.Number)).Debug("projects: link refresh failed: ", github.Redact(err.Error()))
		}
	}
}

// Run sweeps every minute, and makes the followUp readings as they fall due,
// until ctx ends.
func (l *Links) Run(ctx context.Context) {
	tick := time.NewTicker(LinkSweepEvery)
	defer tick.Stop()
	follow := time.NewTicker(followUpEvery)
	defer follow.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			l.Sweep(ctx)
		case <-follow.C:
			l.followUps(ctx)
		}
	}
}

// Outcomes of a manual refresh of one item.
const (
	RefreshDone   = "refreshed"
	RefreshRecent = "recent"
	RefreshFailed = "failed"
	// RefreshLimited: GitHub's request budget is nearly used up, so nothing
	// was asked; the record is untouched.
	RefreshLimited = "limited"
)

// LinkRef names one of a thread's links.
type LinkRef struct {
	Repo   string `json:"repo"`
	Kind   string `json:"kind,omitempty"`
	Number int    `json:"number"`
}

// RefreshResult is what a manual refresh did for one item. The reading itself
// reaches clients on the thread event, not here.
type RefreshResult struct {
	Repo   string `json:"repo"`
	Kind   string `json:"kind"`
	Number int    `json:"number"`
	// Status is refreshed, recent (read under linkManualGap ago or being read
	// now: nothing was asked of GitHub), failed or limited.
	Status string `json:"status" enum:"refreshed,recent,failed,limited"`
	Error  string `json:"error,omitempty"`
}

// RefreshLinksResponse is the answer of a manual refresh.
type RefreshLinksResponse struct {
	Results []RefreshResult `json:"results"`
}

// RefreshThread reads a thread's links from GitHub now: the one named, or all
// of them. Unlike the sweep it reads finished items too. An item the thread
// does not have is db.ErrNotFound.
func (l *Links) RefreshThread(ctx context.Context, threadID string, only *LinkRef) ([]RefreshResult, error) {
	links, err := l.store.ThreadLinks(threadID)
	if err != nil {
		return nil, err
	}
	out := []RefreshResult{}
	found := only == nil
	for _, k := range links {
		if only != nil && !(k.Repo == only.Repo && k.Number == only.Number && (only.Kind == "" || k.Kind == only.Kind)) {
			continue
		}
		found = true
		out = append(out, l.refreshNow(ctx, threadID, k))
	}
	if !found {
		return nil, db.ErrNotFound
	}
	return out, nil
}

// RefreshProject reads the open links of a project's threads from GitHub now,
// least recently read first and at most linkSweepMax of them, as the sweep
// does.
func (l *Links) RefreshProject(ctx context.Context, projectID string) ([]RefreshResult, error) {
	threads, err := l.store.ListThreads(projectID)
	if err != nil {
		return nil, err
	}
	l.readingMu.Lock()
	again := l.Now().Sub(l.projectAsked[projectID]) < LinkProjectGap
	if !again {
		l.projectAsked[projectID] = l.Now()
	}
	l.readingMu.Unlock()
	type pending struct {
		threadID string
		link     db.ThreadLink
	}
	var open []pending
	for _, th := range threads {
		for _, k := range th.Links {
			if k.State == db.LinkStateOpen {
				open = append(open, pending{th.ID, k})
			}
		}
	}
	sort.SliceStable(open, func(i, j int) bool { return open[i].link.RefreshedAt.Before(open[j].link.RefreshedAt) })
	if len(open) > LinkSweepMax {
		open = open[:LinkSweepMax]
	}
	out := make([]RefreshResult, 0, len(open))
	for _, p := range open {
		if ctx.Err() != nil {
			break
		}
		if again {
			out = append(out, RefreshResult{Repo: p.link.Repo, Kind: p.link.Kind, Number: p.link.Number, Status: RefreshRecent})
			continue
		}
		out = append(out, l.refreshNow(ctx, p.threadID, p.link))
	}
	return out, nil
}

// refreshNow is one item's manual read. A failure keeps the last good reading
// and says why, but does not count toward the sweep's back-off: a person
// pressing refresh while gh is signed out must not push the sweep's wait to an
// hour. A reading always publishes, even an unchanged one, since "read just
// now" is what was asked for.
func (l *Links) refreshNow(ctx context.Context, threadID string, k db.ThreadLink) RefreshResult {
	res := RefreshResult{Repo: k.Repo, Kind: k.Kind, Number: k.Number}
	// The stored record, not the caller's copy: it may have been read since.
	if cur, err := l.store.FindThreadLink(threadID, k.Repo, k.Number); err == nil {
		k = *cur
	}
	key := threadID + "|" + k.Repo + "#" + strconv.Itoa(k.Number)
	l.readingMu.Lock()
	if l.reading[key] || l.Now().Sub(k.AttemptedAt) < LinkManualGap {
		l.readingMu.Unlock()
		res.Status = RefreshRecent
		return res
	}
	if until := l.PausedUntil(); !until.IsZero() {
		l.readingMu.Unlock()
		res.Status = RefreshLimited
		res.Error = fmt.Sprintf("GitHub's request budget is nearly used up; reads resume at %s", until.Local().Format("15:04"))
		return res
	}
	l.reading[key] = true
	l.readingMu.Unlock()
	defer func() {
		l.readingMu.Lock()
		delete(l.reading, key)
		l.readingMu.Unlock()
	}()

	fail := func(err error) RefreshResult {
		k.AttemptedAt = l.Now()
		k.LastError = github.Redact(err.Error())
		if serr := l.store.SaveThreadLinkReading(threadID, k); serr != nil {
			logrus.WithError(serr).Warn("projects: cannot save a link's refresh failure")
		}
		l.publish(threadID)
		res.Status, res.Error = RefreshFailed, k.LastError
		return res
	}
	repo, err := RepoOfLink(&k)
	if err != nil {
		return fail(err)
	}
	_, it, err := l.Read(ctx, repo, k.Number)
	if err != nil {
		return fail(err)
	}
	ch, err := l.ApplyReading(threadID, &k, it)
	if err != nil {
		return fail(err)
	}
	l.publish(threadID)
	l.deliver(ch)
	res.Status = RefreshDone
	return res
}

// capConflicts makes a change of entering conflicts quiet (recorded in the
// thread only) unless the coordinator is to hear it: the project turned
// NotifyPRConflicts on and was not told about the same PR within
// conflictWakeGap. Otherwise the conflict is the card's (thread-events.md §11).
// A told change stamps the record. The caller holds l.transitions.
func (l *Links) capConflicts(ch *PRChange) {
	if ch == nil || ch.Kind != EventPRConflicts {
		return
	}
	if !l.notifiesConflicts(ch.ThreadID) {
		ch.Quiet = true
		return
	}
	now := l.Now()
	if last := ch.Link.ConflictsToldAt; last != nil && now.Sub(*last) < conflictWakeGap {
		ch.Quiet = true
		return
	}
	stamped, err := l.store.UpdateThreadLink(ch.ThreadID, ch.Link.Repo, ch.Link.Kind, ch.Link.Number, func(k *db.ThreadLink) { k.ConflictsToldAt = &now })
	if err != nil {
		logrus.WithError(err).Warn("projects: cannot stamp a PR's conflict event")
		return
	}
	ch.Link = stamped
}

// notifiesConflicts reports whether the project of a thread wakes its
// coordinator about conflicts.
func (l *Links) notifiesConflicts(threadID string) bool {
	t, err := l.store.GetThread(threadID)
	if err != nil {
		return false
	}
	p, err := l.store.GetProject(t.ProjectID)
	return err == nil && p.NotifyPRConflicts
}

// deliver hands changes to whoever tells the coordinator; nils are skipped.
func (l *Links) deliver(changes ...*PRChange) {
	var out []PRChange
	for _, c := range changes {
		if c != nil {
			out = append(out, *c)
		}
	}
	if len(out) > 0 && l.Events != nil {
		l.Events(out)
	}
}

// FollowUp asks for one reading of the thread's unsettled PRs, followUpAfter
// from now: after each of its GitHub calls and at the end of each of its
// turns, so a push that cleared a conflict (through create_pr or a plain git
// push) takes the mark off the card without anyone polling. One reading per
// FollowUpsDue is a copy of the pending follow-up readings: when each
// thread's is due.
func (l *Links) FollowUpsDue() map[string]time.Time {
	l.followMu.Lock()
	defer l.followMu.Unlock()
	return maps.Clone(l.followDue)
}

// thread is pending at a time; calls before it is due join it. Run makes it.
func (l *Links) FollowUp(threadID string) {
	l.followMu.Lock()
	defer l.followMu.Unlock()
	if _, ok := l.followDue[threadID]; !ok {
		l.followDue[threadID] = l.Now().Add(followUpAfter)
	}
}

// AfterTurn follows a thread's turn with a reading when it has a PR the card
// may show wrong; a thread without one costs nothing.
func (l *Links) AfterTurn(threadID string) {
	links, err := l.store.ThreadLinks(threadID)
	if err != nil {
		return
	}
	for i := range links {
		if unsettled(&links[i]) {
			l.FollowUp(threadID)
			return
		}
	}
}

// followUps makes the readings that are due: each thread's unsettled PRs,
// one request each, skipped while GitHub's request budget is low.
func (l *Links) followUps(ctx context.Context) {
	now := l.Now()
	var due []string
	l.followMu.Lock()
	for id, at := range l.followDue {
		if !now.Before(at) {
			due = append(due, id)
			delete(l.followDue, id)
		}
	}
	l.followMu.Unlock()
	if len(due) == 0 || !l.PausedUntil().IsZero() {
		return
	}
	var changes []*PRChange
	defer func() { l.deliver(changes...) }()
	for _, id := range due {
		links, err := l.store.ThreadLinks(id)
		if err != nil {
			continue
		}
		for i := range links {
			if ctx.Err() != nil {
				return
			}
			if !unsettled(&links[i]) {
				continue
			}
			ch, err := l.refresh(ctx, id, &links[i])
			changes = append(changes, ch)
			if err != nil {
				logrus.WithField("link", fmt.Sprintf("%s#%d", links[i].Repo, links[i].Number)).Debug("projects: reading a PR after the thread's work failed: ", github.Redact(err.Error()))
			}
		}
	}
}

// authorize puts a to the user and returns nil only when they allow it. A
// refusal is an error the model reads as the user's decision, not a failure to
// retry; nothing has been changed when it returns one.
func (l *Links) authorize(ctx context.Context, t *db.Thread, a Approval) error {
	if l.Approve == nil {
		return errors.New("this needs the user's approval, and there is no way to ask for it here: " + a.Reason)
	}
	ok, why, err := l.Approve(ctx, t.ID, a)
	if err != nil {
		return errors.New("the user was not asked: " + err.Error())
	}
	if !ok {
		msg := "the user did not approve this (" + a.Reason + "), so nothing was changed"
		if why != "" {
			msg += ": " + why
		}
		return errors.New(msg)
	}
	return nil
}

// PRFiles lists a PR's files from GitHub, kept for prFilesCacheFor.
func (l *Links) PRFiles(ctx context.Context, t *db.Thread, number int) ([]github.File, error) {
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return nil, err
	}
	key := lc.repo.Slug() + "#" + fmt.Sprint(number)
	l.filesMu.Lock()
	e, ok := l.files[key]
	l.filesMu.Unlock()
	if ok && l.Now().Sub(e.at) < prFilesCacheFor {
		return e.files, nil
	}
	files, err := l.gh.PRFiles(ctx, lc.repo, number)
	if err != nil {
		return nil, err
	}
	l.filesMu.Lock()
	l.files[key] = prFilesEntry{at: l.Now(), files: files}
	l.filesMu.Unlock()
	return files, nil
}

func RepoOfLink(k *db.ThreadLink) (github.Repo, error) {
	parts := strings.Split(k.Repo, "/")
	if len(parts) != 2 {
		return github.Repo{}, fmt.Errorf("unsupported repository %q", k.Repo)
	}
	return github.Repo{Owner: parts[0], Name: parts[1]}, nil
}

// commitsAhead counts the commits head has beyond base, trying the local base
// branch and then origin's. ok is false when neither could be read.
func commitsAhead(ctx context.Context, dir, base, head string) (int, bool) {
	for _, ref := range []string{base, "origin/" + base} {
		out, err := gitcli.Run(ctx, dir, "rev-list", "--count", ref+".."+head)
		if err != nil {
			continue
		}
		if n, err := strconv.Atoi(out); err == nil {
			return n, true
		}
	}
	return 0, false
}

// pushBranch publishes one branch of the thread to GitHub the tools' way (gr:
// https, the tools' credential, none of the user's git setup), not over
// origin; origin's remote-tracking branch is then moved as a push to origin
// would. The refspec names only that branch's commit, so it can neither touch
// another branch nor delete one. With lease nil it is a plain push, which can
// only fast-forward. Otherwise it is --force-with-lease on the commit *lease
// names (empty: the branch must not be on GitHub), so it overwrites that commit
// and whatever the thread pushed before it, and nothing a person or another
// thread added since.
func pushBranch(ctx context.Context, dir string, gr github.Remote, branch string, lease *string) error {
	sha, err := gitcli.Run(ctx, dir, "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return fmt.Errorf("pushing %s failed: %w", branch, err)
	}
	args := []string{"push", "--quiet"}
	if lease != nil {
		args = append(args, "--force-with-lease=refs/heads/"+branch+":"+*lease)
	}
	if msg, err := gr.Run(ctx, dir, 2*time.Minute, append(args, gr.URL, sha+":refs/heads/"+branch)...); err != nil {
		if msg == "" {
			msg = err.Error()
		}
		switch {
		case lease != nil && (strings.Contains(msg, "stale info") || strings.Contains(msg, "[rejected]")):
			seen := "never saw the branch"
			if *lease != "" {
				seen = "last saw it at " + (*lease)[:min(len(*lease), 10)]
			}
			now := ""
			if f := strings.Fields(lsRemote(ctx, dir, gr, branch)); len(f) > 0 {
				now = f[0][:min(len(f[0]), 10)]
			}
			if now == "" && *lease != "" {
				// The branch is gone from GitHub (deleted after a merge, say) but this
				// checkout still has its tracking ref.
				return fmt.Errorf("force-pushing %s was refused: GitHub no longer has branch %s, but this checkout still remembers it at %s. Nothing was pushed. Run `git fetch --prune origin` and call create_pr again (without force, a new branch needs none). git said: %s", branch, branch, (*lease)[:min(len(*lease), 10)], utils.Clip(msg, 400))
			}
			if now == "" {
				now = "unknown"
			}
			return fmt.Errorf("force-pushing %s was refused to protect commits on GitHub: origin/%s is at %s, this checkout %s, so a force would overwrite commits you have not seen. Nothing was pushed. Run `git fetch origin`, look at `git log %s..origin/%s`, rebase onto origin/%s and call create_pr with force=true again. git said: %s", branch, branch, now, seen, branch, branch, branch, utils.Clip(msg, 400))
		// Only a push that lost to newer commits earns the rebase advice; a
		// hook or a protected branch rejects for other reasons.
		case strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first"):
			return fmt.Errorf("pushing %s was rejected because GitHub has commits it does not: rebase onto origin/%s and try again (after a rebase, create_pr with force=true): %s", branch, branch, utils.Clip(msg, 400))
		case strings.Contains(msg, "Authentication failed") || strings.Contains(msg, "could not read Username") || strings.Contains(msg, "returned error: 403"):
			return fmt.Errorf("pushing %s failed: GitHub did not accept the %s sign-in for it (the user can run `gh auth login`, or `gh auth refresh -s repo`): %s", branch, orGH(gr.Cred.Source), utils.Clip(msg, 400))
		}
		return fmt.Errorf("pushing %s failed: %s", branch, utils.Clip(msg, 600))
	}
	if _, err := gitcli.Run(ctx, dir, "update-ref", "refs/remotes/origin/"+branch, sha); err != nil {
		logrus.WithError(err).Warn("projects: cannot move origin's tracking branch after a push")
	}
	return nil
}

func orGH(source string) string {
	if source == "" {
		return "gh"
	}
	return source
}

// OrUnread names a PR field GitHub has not been asked about yet.
func OrUnread(s string) string {
	if s == "" {
		return "unread"
	}
	return s
}

// The names of the GitHub tools, as their permission rules and approvals
// name them; github_tools.go registers them.
const (
	ToolCreateIssue = "create_issue"
	ToolCreatePR    = "create_pr"
	ToolUpdate      = "update"
	ToolComment     = "comment"
	ToolView        = "view"
	ToolMerge       = "merge"
	ToolClose       = "close"
)

// How a thread's branch is merged, on GitHub: its PR is squash-merged there, or
// only opened (a merge request) and left for review. There is no third way, and
// nothing is merged in the local checkout.
const (
	MergeSquash       = "squash"
	MergeMergeRequest = "merge_request"
)

func OrBranch(base string) string {
	if base == "" {
		return "its base branch"
	}
	return base
}

// Kinds of a GitHub event, as the envelope's kind attribute says them.
// EventPRConflicts is the one that needs the user (needs_user="true");
// EventPRConflictsGone is only ever recorded in the thread, never sent.
const (
	EventPRMerged        = "pr_merged"
	EventPRClosed        = "pr_closed"
	EventPRConflicts     = "pr_conflicts"
	EventPRConflictsGone = "pr_conflicts_gone"
)

// conflictWakeGap is how soon after telling the coordinator about a PR's
// conflicts it may be told about the same PR again, when it left them and came
// back. The time is kept on the PR's record (ConflictsToldAt), so a restart
// does not forget it. A conflict that stays is one event whatever this says:
// the record keeps its merge state through unknown readings (keepMergeState).
const conflictWakeGap = 30 * time.Minute

// PRChange is one change of a PR the thread opened: Link is the record as it
// is now. Quiet is set for a change that is only recorded in the thread.
type PRChange struct {
	ThreadID string
	Kind     string
	Link     db.ThreadLink
	Quiet    bool
}

// Sentence is what happened to the PR; withTitle adds its title.
func (c PRChange) Sentence(withTitle bool) string {
	name := fmt.Sprintf("PR #%d", c.Link.Number)
	if withTitle && strings.TrimSpace(c.Link.Title) != "" {
		name += fmt.Sprintf(" %q", utils.Clip(c.Link.Title, 120))
	}
	switch c.Kind {
	case EventPRMerged:
		if c.Link.Base != "" {
			return name + " was merged into " + c.Link.Base + "."
		}
		return name + " was merged."
	case EventPRConflicts:
		if c.Link.Base != "" {
			return name + " has merge conflicts with " + c.Link.Base + "."
		}
		return name + " has merge conflicts."
	case EventPRConflictsGone:
		return fmt.Sprintf("Conflicts on PR #%d are resolved.", c.Link.Number)
	}
	return name + " was closed without merging."
}

// Conflicting is a merge state of an open PR that cannot be merged as it is.
func Conflicting(k *db.ThreadLink) bool {
	return k.State == db.LinkStateOpen && k.MergeState == "conflicts"
}

// prTransition is the kind of event a record's move from before to after is,
// or "" when it is none. Only an open PR the thread opened counts (a new
// record starts open, so its first reading counts too), and only a move out
// of open, into conflicts from any other merge state, or out of them to a
// state GitHub has settled on: a finished record read again, or a conflict
// that is still there, is no change.
func prTransition(before db.ThreadLink, after *db.ThreadLink) string {
	if after.Kind != db.LinkPR || after.Role != db.LinkOpened || before.State != db.LinkStateOpen {
		return ""
	}
	switch after.State {
	case db.LinkStateMerged:
		return EventPRMerged
	case db.LinkStateClosed:
		return EventPRClosed
	}
	switch {
	case Conflicting(after) && !Conflicting(&before):
		return EventPRConflicts
	case Conflicting(&before) && after.State == db.LinkStateOpen && after.MergeState != "" && after.MergeState != "unknown" && after.MergeState != "conflicts":
		return EventPRConflictsGone
	}
	return ""
}

// changeOf is the change a record's move from before to the state it now has
// is, or nil. A change of conflicts is recorded only (Quiet) when it is the
// leaving of them.
func changeOf(threadID string, before db.ThreadLink, after *db.ThreadLink) *PRChange {
	kind := prTransition(before, after)
	if kind == "" {
		return nil
	}
	return &PRChange{ThreadID: threadID, Kind: kind, Link: *after, Quiet: kind == EventPRConflictsGone}
}

// unsettled is an open PR of the thread's own whose card may be out of date
// after a push: GitHub last said it conflicts, or has not said whether it
// merges cleanly.
func unsettled(k *db.ThreadLink) bool {
	return k.Kind == db.LinkPR && k.Role == db.LinkOpened && k.State == db.LinkStateOpen &&
		(k.MergeState == "conflicts" || k.MergeState == "unknown" || k.MergeState == "")
}

// Approval is a request a tool makes of the user from inside its own call: the
// action is outside what a thread may do on its own (another thread's branch, a
// force over commits it has not seen, a PR it did not open), so it is put to the
// user as an ordinary approval card, in the web and in IM, and runs only if they
// allow it. Permission rules name a tool and cannot see its arguments, which is
// why the tool asks itself. See .design/github-tools.md ("Beyond the boundary").
type Approval struct {
	// Tool is the full name of the tool asking; Summary is the card's one line.
	Tool, Summary string
	// Reason says why this call needs the user (one clause per boundary crossed).
	Reason string
	// Input is shown on the card.
	Input map[string]any
	// Key, when set, lets "allow for this thread" remember the answer for this
	// exact request; empty means the answer is for this call only.
	Key string
}

// Approver asks the user about a. denied is why not, when the user said no.
type Approver func(ctx context.Context, threadID string, a Approval) (allowed bool, denied string, err error)

const (
	// prFilesCacheFor is how long the files of one PR are kept, so that opening
	// its files one after the other asks GitHub once.
	prFilesCacheFor = 2 * time.Minute
)

type prFilesEntry struct {
	at    time.Time
	files []github.File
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
	return humanBranch(t.Branch), strings.TrimSpace(b.String()), "commits"
}

// humanBranch spells a branch name out as gh does: separators become spaces
// and the first letter is a capital.
func humanBranch(name string) string {
	s := strings.NewReplacer("-", " ", "_", " ").Replace(name)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// followUpAfter is how long after a thread's GitHub call or turn its unsettled
// PRs are read: GitHub works a PR's mergeability out a few seconds after a
// push, and answers unknown until then. followUpEvery is how often Run looks
// for readings that are due.
const (
	followUpAfter = 15 * time.Second
	followUpEvery = 5 * time.Second
)

// The groups of GitHub actions a project can let its threads do without a
// card (db.Project.GitHubAuto). Each call names the groups it belongs to; it
// runs on its own only when the project auto-approves all of them, else the
// tool puts it to the user. See .design/thread-permissions.md.
const (
	// GitHubPublish: open issues, comment, open and update the thread's own
	// PRs (with a plain push of its own branches), edit what the thread opened.
	GitHubPublish = "publish"
	// GitHubRewrite: force-push (with a lease) a branch the thread created or
	// opened a PR from.
	GitHubRewrite = "rewrite"
	// GitHubOthers: edit an issue or PR the thread did not open, push another
	// thread's branch.
	GitHubOthers = "others"
	// GitHubClose: close an issue or PR, whoever opened it.
	GitHubClose = "close"
	// GitHubMerge: merge a PR on GitHub.
	GitHubMerge = "merge"
)

// GitHubGroups are the groups, in the order the settings show them.
var GitHubGroups = []string{GitHubPublish, GitHubRewrite, GitHubOthers, GitHubClose, GitHubMerge}

// githubAutoOf is the groups p auto-approves. A project saved before the
// setting existed keeps what thread_github_access gave it (the store migrates
// such rows; this covers a row read before that).
func githubAutoOf(p *db.Project) []string {
	if p.GitHubAuto != nil {
		return p.GitHubAuto
	}
	if p.ThreadGitHubAccess == GitHubAsk {
		return []string{}
	}
	return []string{GitHubPublish}
}

// gateCall is what one tool call asks of the gate: the groups it belongs to,
// and why it is never automatic (a default or protected head, a force on a
// branch the thread does not own), when it is not.
type gateCall struct {
	groups []string
	never  []string
}

type userActsKey struct{}

// ByUser marks ctx as an action the user started themselves (the Merge
// dialog): their click is the approval, so no gate asks again.
func ByUser(ctx context.Context) context.Context { return context.WithValue(ctx, userActsKey{}, true) }

func isByUser(ctx context.Context) bool { v, _ := ctx.Value(userActsKey{}).(bool); return v }

// gate lets a call run when the project auto-approves all of its groups, or
// puts it to the user on a. A call that is never automatic is always put to
// the user, and "allow for this thread" then remembers only its exact target
// (a.Key as the caller set it); any other remembers its groups.
func (l *Links) gate(ctx context.Context, t *db.Thread, g gateCall, a Approval) error {
	if isByUser(ctx) {
		return nil
	}
	groups := slices.Clone(g.groups)
	slices.Sort(groups)
	groups = slices.Compact(groups)
	if len(g.never) > 0 {
		if a.Reason != "" {
			a.Reason = strings.Join(g.never, "; ") + "; " + a.Reason
		} else {
			a.Reason = strings.Join(g.never, "; ")
		}
		return l.authorize(ctx, t, a)
	}
	p, err := l.store.GetProject(t.ProjectID)
	if err != nil {
		return err
	}
	auto := githubAutoOf(p)
	var off []string
	for _, g := range groups {
		if !slices.Contains(auto, g) {
			off = append(off, g)
		}
	}
	if len(off) == 0 {
		return nil
	}
	a.Key = "github\x00" + strings.Join(groups, "+")
	if a.Reason == "" {
		a.Reason = "the project does not auto-approve " + strings.Join(off, ", ")
	} else {
		a.Reason += "; the project does not auto-approve " + strings.Join(off, ", ")
	}
	return l.authorize(ctx, t, a)
}

// GitHubAccess values of db.Project.ThreadGitHubAccess. Empty is allow.
const (
	GitHubAsk   = "ask"
	GitHubAllow = "allow"
)
