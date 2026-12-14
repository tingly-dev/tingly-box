package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// GitHubStack is a stack of PRs as GitHub holds it: PRs linked to merge
// bottom-up into Base, each based on the branch of the one below.
// See .design/stacked-prs.md.
type GitHubStack struct {
	Number int
	// Base is the branch the stack merges into.
	Base string
	// Open is false once every PR of it is merged or closed.
	Open bool
	// PRs are bottom first.
	PRs []GitHubStackPR
}

// GitHubStackPR is one PR of a stack.
type GitHubStackPR struct {
	Number     int
	Title      string
	URL        string
	State      string // open, closed or merged
	Draft      bool
	Head, Base string
}

// AsyncMergeRequest is what an async merge asks for. Every field may be
// empty: GitHub then takes the repository's default merge method, the PR's
// head at the time it runs, and the merge queue when the base has one.
type AsyncMergeRequest struct {
	// Method is "squash", "merge" or "rebase".
	Method string
	// SHA is the head the caller means to merge; GitHub refuses a moved head.
	SHA string
	// Title and Message word a direct merge's commit.
	Title, Message string
}

// Async merge statuses, as GitHub words them.
const (
	AsyncPending  = "pending"
	AsyncMerged   = "merged"
	AsyncEnqueued = "enqueued"
	AsyncFailed   = "failed"
)

// AsyncMerge is where an async merge request stands.
type AsyncMerge struct {
	// Status is AsyncPending, AsyncMerged, AsyncEnqueued or AsyncFailed.
	Status string
	// UUID names the request, to read its result.
	UUID string
	// Message is GitHub's word on it: why it failed, for one.
	Message string
	// SHA is the merge commit once merged.
	SHA string
}

// Done is whether the request has ended: merged, failed or handed to the
// merge queue (where the merge itself happens later).
func (a AsyncMerge) Done() bool { return a.Status != AsyncPending }

// asyncMergeWait is how long MergeAsyncOnce waits before it reads a pending
// merge's result, once. A stack of a few PRs takes GitHub a second or two.
const asyncMergeWait = 6 * time.Second

// MergeAsyncOnce asks GitHub to merge PR number in the background and, when
// the answer is still pending, reads the result once after at most wait: no
// polling. A result still pending then is returned as such; GitHub finishes
// it anyway, and the next reading of the PR shows the outcome.
func MergeAsyncOnce(ctx context.Context, gh GitHub, r GitHubRepo, number int, req AsyncMergeRequest, wait time.Duration) (AsyncMerge, error) {
	res, err := gh.MergeAsync(ctx, r, number, req)
	if err != nil || res.Done() || res.UUID == "" {
		return res, err
	}
	if wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return res, nil
		case <-timer.C:
		}
	}
	later, err := gh.MergeAsyncResult(ctx, r, number, res.UUID)
	if err != nil {
		// The merge was accepted; only its result could not be read.
		return res, nil
	}
	if later.UUID == "" {
		later.UUID = res.UUID
	}
	return later, nil
}

type ghStackPR struct {
	Number   int     `json:"number"`
	Title    string  `json:"title"`
	HTMLURL  string  `json:"html_url"`
	State    string  `json:"state"`
	Draft    bool    `json:"draft"`
	MergedAt *string `json:"merged_at"`
	Head     struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

type ghStack struct {
	Number int  `json:"number"`
	Open   bool `json:"open"`
	Base   struct {
		Ref string `json:"ref"`
	} `json:"base"`
	PullRequests []ghStackPR `json:"pull_requests"`
}

func (s ghStack) stack() *GitHubStack {
	out := &GitHubStack{Number: s.Number, Base: s.Base.Ref, Open: s.Open, PRs: make([]GitHubStackPR, 0, len(s.PullRequests))}
	for _, p := range s.PullRequests {
		state := p.State
		if p.MergedAt != nil && *p.MergedAt != "" {
			state = "merged"
		}
		out.PRs = append(out.PRs, GitHubStackPR{Number: p.Number, Title: p.Title, URL: p.HTMLURL, State: state, Draft: p.Draft, Head: p.Head.Ref, Base: p.Base.Ref})
	}
	return out
}

// StackOf finds the stack in the list GitHub filters by the PR, then reads
// it whole: the list's entries carry no titles or bases.
func (g ghCLI) StackOf(ctx context.Context, r GitHubRepo, number int) (*GitHubStack, error) {
	var list []ghStack
	q := url.Values{"pull_request": {strconv.Itoa(number)}}
	if err := g.api(ctx, r, "GET", r.path()+"/stacks?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	var full ghStack
	if err := g.api(ctx, r, "GET", fmt.Sprintf("%s/stacks/%d", r.path(), list[0].Number), nil, &full); err != nil {
		return nil, err
	}
	return full.stack(), nil
}

func (g ghCLI) CreateStack(ctx context.Context, r GitHubRepo, numbers []int) (*GitHubStack, error) {
	if len(numbers) < 2 {
		return nil, errors.New("a stack needs at least two PRs")
	}
	var out ghStack
	if err := g.api(ctx, r, "POST", r.path()+"/stacks", map[string]any{"pull_requests": numbers}, &out); err != nil {
		return nil, err
	}
	return out.stack(), nil
}

type ghAsyncMerge struct {
	Status  string `json:"status"`
	Details struct {
		Message string `json:"message"`
		UUID    string `json:"uuid"`
		SHA     string `json:"sha"`
	} `json:"details"`
}

func (a ghAsyncMerge) merge() AsyncMerge {
	return AsyncMerge{Status: a.Status, UUID: a.Details.UUID, Message: clip(a.Details.Message, 300), SHA: a.Details.SHA}
}

func (g ghCLI) MergeAsync(ctx context.Context, r GitHubRepo, number int, req AsyncMergeRequest) (AsyncMerge, error) {
	body := map[string]any{}
	if req.Method != "" {
		body["merge_method"] = req.Method
	}
	if req.SHA != "" {
		body["sha"] = req.SHA
	}
	if req.Title != "" {
		body["commit_title"] = req.Title
		body["commit_message"] = req.Message
	}
	var out ghAsyncMerge
	if err := g.api(ctx, r, "PUT", fmt.Sprintf("%s/pulls/%d/merge-async", r.path(), number), body, &out); err != nil {
		return AsyncMerge{}, err
	}
	if out.Status == "" {
		return AsyncMerge{}, fmt.Errorf("GitHub gave no status for the merge of PR #%d", number)
	}
	return out.merge(), nil
}

func (g ghCLI) MergeAsyncResult(ctx context.Context, r GitHubRepo, number int, uuid string) (AsyncMerge, error) {
	var out ghAsyncMerge
	if err := g.api(ctx, r, "GET", fmt.Sprintf("%s/pulls/%d/merge-async/%s", r.path(), number, url.PathEscape(uuid)), nil, &out); err != nil {
		return AsyncMerge{}, err
	}
	return out.merge(), nil
}

func (g ghCLI) AddToStack(ctx context.Context, r GitHubRepo, stack int, numbers []int) (*GitHubStack, error) {
	var out ghStack
	if err := g.api(ctx, r, "POST", fmt.Sprintf("%s/stacks/%d/add", r.path(), stack), map[string]any{"pull_requests": numbers}, &out); err != nil {
		return nil, err
	}
	return out.stack(), nil
}
