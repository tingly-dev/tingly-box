package project

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The fake GitHub's stacks: linked explicitly, merged bottom-up and all or
// none through the async endpoint, like GitHub's (see .research/github-stacked-prs.md).

func (g *fakeGitHub) stackHolding(n int) *GitHubStack {
	for _, st := range g.stacks {
		for _, p := range st.PRs {
			if p.Number == n {
				return st
			}
		}
	}
	return nil
}

func (g *fakeGitHub) StackOf(_ context.Context, r GitHubRepo, n int) (*GitHubStack, error) {
	err := g.log("stack-of %s #%d", r.Slug(), n)
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.stackHolding(n)
	if st == nil || err != nil {
		return nil, err
	}
	out := &GitHubStack{Number: st.Number, Base: st.Base, Open: st.Open}
	for _, p := range st.PRs {
		it := g.items[p.Number]
		out.PRs = append(out.PRs, GitHubStackPR{Number: it.Number, Title: it.Title, URL: it.URL, State: it.State, Draft: it.Draft, Head: it.Head, Base: it.Base})
	}
	return out, nil
}

func (g *fakeGitHub) CreateStack(_ context.Context, r GitHubRepo, nums []int) (*GitHubStack, error) {
	if err := g.log("create-stack %s %v", r.Slug(), nums); err != nil {
		return nil, err
	}
	if g.stackFail != nil {
		return nil, g.stackFail
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, n := range nums {
		it, ok := g.items[n]
		if !ok || it.State != "open" || (i > 0 && it.Base != g.items[nums[i-1]].Head) {
			return nil, fmt.Errorf("GitHub POST repos/%s/stacks: HTTP 422 the pull requests cannot form a stack", r.Slug())
		}
	}
	if g.stacks == nil {
		g.stacks = map[int]*GitHubStack{}
	}
	// Stacks share GitHub's numbers with PRs; far apart here, so tests read well.
	st := &GitHubStack{Number: 901 + len(g.stacks), Base: g.items[nums[0]].Base, Open: true}
	for i, n := range nums {
		it := g.items[n]
		it.Stack = &db.LinkStack{Number: st.Number, Position: i + 1, Size: len(nums), Base: st.Base}
		g.items[n] = it
		st.PRs = append(st.PRs, GitHubStackPR{Number: n})
	}
	g.stacks[st.Number] = st
	return st, nil
}

func (g *fakeGitHub) AddToStack(_ context.Context, r GitHubRepo, number int, nums []int) (*GitHubStack, error) {
	if err := g.log("add-to-stack %s #%d %v", r.Slug(), number, nums); err != nil {
		return nil, err
	}
	if g.stackFail != nil {
		return nil, g.stackFail
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.stacks[number]
	if st == nil || len(nums) == 0 || g.items[nums[0]].Base != g.items[st.PRs[len(st.PRs)-1].Number].Head {
		return nil, fmt.Errorf("GitHub POST repos/%s/stacks/%d/add: HTTP 422 the pull requests cannot extend the stack", r.Slug(), number)
	}
	for _, n := range nums {
		st.PRs = append(st.PRs, GitHubStackPR{Number: n})
	}
	for i, p := range st.PRs {
		it := g.items[p.Number]
		it.Stack = &db.LinkStack{Number: st.Number, Position: i + 1, Size: len(st.PRs), Base: st.Base}
		g.items[p.Number] = it
	}
	return st, nil
}

// landStack merges n and every open PR below it in its stack (n alone when
// it is in none). g.mu is held.
func (g *fakeGitHub) landStack(n int) {
	st := g.stackHolding(n)
	if st == nil {
		it := g.items[n]
		it.State = "merged"
		g.items[n] = it
		return
	}
	for _, p := range st.PRs {
		it := g.items[p.Number]
		if it.State == "open" {
			it.State = "merged"
			g.items[p.Number] = it
		}
		if p.Number == n {
			break
		}
	}
}

func (g *fakeGitHub) MergeAsync(_ context.Context, r GitHubRepo, n int, req AsyncMergeRequest) (AsyncMerge, error) {
	if err := g.log("merge-async %s #%d method=%s", r.Slug(), n, req.Method); err != nil {
		return AsyncMerge{}, err
	}
	if g.asyncFail != nil {
		return AsyncMerge{}, g.asyncFail
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	uuid := fmt.Sprintf("u-%d", n)
	switch {
	case g.asyncQueued:
		return AsyncMerge{Status: AsyncEnqueued, UUID: uuid, Message: "added to the merge queue"}, nil
	case g.asyncFailed != "":
		return AsyncMerge{Status: AsyncFailed, UUID: uuid, Message: g.asyncFailed}, nil
	case g.asyncPending:
		if g.asyncLater == nil {
			g.asyncLater = map[string]int{}
		}
		g.asyncLater[uuid] = n
		return AsyncMerge{Status: AsyncPending, UUID: uuid}, nil
	}
	g.landStack(n)
	return AsyncMerge{Status: AsyncMerged, UUID: uuid, SHA: "abc123"}, nil
}

func (g *fakeGitHub) MergeAsyncResult(_ context.Context, r GitHubRepo, n int, uuid string) (AsyncMerge, error) {
	if err := g.log("merge-async-result %s #%d %s", r.Slug(), n, uuid); err != nil {
		return AsyncMerge{}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.asyncLater[uuid]; !ok {
		return AsyncMerge{}, fmt.Errorf("GitHub GET merge-async/%s: HTTP 404", uuid)
	}
	delete(g.asyncLater, uuid)
	g.landStack(n)
	return AsyncMerge{Status: AsyncMerged, SHA: "abc123"}, nil
}

// stackFixture is a thread recording three PRs that chain a → b → c on main.
func stackFixture(t *testing.T) (*linksFixture, [3]int) {
	t.Helper()
	f := newLinksFixture(t)
	f.links.stackMergeWait = 0
	repo := GitHubRepo{Owner: "acme", Name: "widgets"}
	th := f.thread(t)
	var nums [3]int
	heads := []string{"tp/a", "tp/b", "tp/c"}
	base := "main"
	for i, h := range heads {
		it := f.gh.add(db.LinkPR, "PR "+h, func(it *GitHubItem) { it.Head, it.Base, it.CI, it.MergeState = h, base, "passing", "ready" })
		_, err := f.links.record(th, repo, db.LinkPR, db.LinkOpened, it)
		require.NoError(t, err)
		nums[i], base = it.Number, h
	}
	return f, nums
}

func (f *linksFixture) prRec(t *testing.T, n int) db.ThreadLink {
	t.Helper()
	k, err := f.store.FindThreadLink(f.worker.ID, "acme/widgets", n)
	require.NoError(t, err)
	return *k
}

func TestStackPreviewOfAChainNobodyLinked(t *testing.T) {
	f, n := stackFixture(t)
	pre, err := f.links.StackPreview(context.Background(), f.worker.ID, "acme/widgets", n[1])
	require.NoError(t, err)
	assert.Equal(t, 0, pre.StackNumber, "not linked on GitHub")
	assert.Equal(t, "main", pre.Base)
	require.Len(t, pre.PRs, 3)
	var got []string
	for _, p := range pre.PRs {
		got = append(got, fmt.Sprintf("#%d %s→%s lands=%t ci=%s", p.Number, p.Head, p.Base, p.Lands, p.CI))
	}
	assert.Equal(t, []string{
		fmt.Sprintf("#%d tp/a→main lands=true ci=passing", n[0]),
		fmt.Sprintf("#%d tp/b→tp/a lands=true ci=passing", n[1]),
		fmt.Sprintf("#%d tp/c→tp/b lands=false ci=passing", n[2]),
	}, got, "bottom first; up to the asked PR lands")
	assert.NotContains(t, strings.Join(f.gh.called(), "\n"), "create-stack", "a preview changes nothing")
}

func TestStackPreviewOfALoneOrUnknownPR(t *testing.T) {
	f := newLinksFixture(t)
	it := f.gh.add(db.LinkPR, "alone", func(it *GitHubItem) { it.Head, it.Base = "tp/work", "main" })
	_, err := f.links.record(f.thread(t), GitHubRepo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, it)
	require.NoError(t, err)
	_, err = f.links.StackPreview(context.Background(), f.worker.ID, "acme/widgets", it.Number)
	assert.ErrorIs(t, err, ErrNotStacked)
	_, err = f.links.StackPreview(context.Background(), f.worker.ID, "acme/widgets", 999)
	assert.ErrorIs(t, err, db.ErrNotFound)
}

// The user's usual path on github.com, from the panel: link the chain, then
// merge it up to the top in one async request.
func TestMergeStackLinksTheChainThenMergesItAllOrNone(t *testing.T) {
	f, n := stackFixture(t)
	res, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], MergeSquash)
	require.NoError(t, err)
	assert.Equal(t, AsyncMerged, res.Status)
	assert.True(t, res.Linked)
	assert.Equal(t, []int{n[0], n[1], n[2]}, res.Merged)

	calls := strings.Join(f.gh.called(), "\n")
	assert.Contains(t, calls, fmt.Sprintf("create-stack acme/widgets [%d %d %d]", n[0], n[1], n[2]))
	assert.Contains(t, calls, fmt.Sprintf("merge-async acme/widgets #%d method=squash", n[2]))
	assert.NotContains(t, calls, "squash-pr", "never the sync merge GitHub refuses for a stack")
	assert.NotContains(t, calls, "merge-async-result", "a merged answer is not read again")

	for i, num := range n {
		k := f.prRec(t, num)
		assert.Equal(t, db.LinkStateMerged, k.State, num)
		require.NotNil(t, k.Stack, num)
		assert.Equal(t, i+1, k.Stack.Position)
		assert.Equal(t, "main", k.MergedInto, "an upper PR's base is the branch below, but it landed on the stack's base")
		assert.Equal(t, "main", k.DefaultBranch)
	}
}

func TestMergeStackUpToTheMiddleLeavesTheTopOpen(t *testing.T) {
	f, n := stackFixture(t)
	_, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[1], MergeCommit)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(f.gh.called(), "\n"), fmt.Sprintf("merge-async acme/widgets #%d method=merge", n[1]))
	assert.Equal(t, db.LinkStateMerged, f.prRec(t, n[0]).State)
	assert.Equal(t, db.LinkStateMerged, f.prRec(t, n[1]).State)
	assert.Equal(t, db.LinkStateOpen, f.prRec(t, n[2]).State)
}

// A stack GitHub already holds is not linked again.
func TestMergeStackOfALinkedStack(t *testing.T) {
	f, n := stackFixture(t)
	_, err := f.gh.CreateStack(context.Background(), GitHubRepo{Owner: "acme", Name: "widgets"}, n[:])
	require.NoError(t, err)
	f.gh.calls = nil
	pre, err := f.links.StackPreview(context.Background(), f.worker.ID, "acme/widgets", n[2])
	require.NoError(t, err)
	assert.NotZero(t, pre.StackNumber)
	res, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], MergeSquash)
	require.NoError(t, err)
	assert.False(t, res.Linked)
	assert.NotContains(t, strings.Join(f.gh.called(), "\n"), "create-stack")
}

// A pending answer is read once after the wait: no polling.
func TestMergeStackReadsAPendingResultOnce(t *testing.T) {
	f, n := stackFixture(t)
	f.gh.asyncPending = true
	res, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], MergeSquash)
	require.NoError(t, err)
	assert.Equal(t, AsyncMerged, res.Status)
	results := 0
	for _, c := range f.gh.called() {
		if strings.HasPrefix(c, "merge-async-result") {
			results++
		}
	}
	assert.Equal(t, 1, results)
	assert.Equal(t, db.LinkStateMerged, f.prRec(t, n[0]).State)
}

func TestMergeStackQueuedOrFailedLeavesTheRecordsOpen(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		set          func(*fakeGitHub)
	}{
		{"queued", AsyncEnqueued, func(g *fakeGitHub) { g.asyncQueued = true }},
		{"failed", AsyncFailed, func(g *fakeGitHub) { g.asyncFailed = "Required status check \"ci\" is failing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, n := stackFixture(t)
			tc.set(f.gh)
			res, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], MergeSquash)
			require.NoError(t, err)
			assert.Equal(t, tc.status, res.Status)
			assert.Empty(t, res.Merged)
			if tc.status == AsyncFailed {
				assert.Contains(t, res.Message, "Required status check")
			}
			for _, num := range n {
				assert.Equal(t, db.LinkStateOpen, f.prRec(t, num).State)
			}
		})
	}
}

func TestMergeStackRefusals(t *testing.T) {
	f, n := stackFixture(t)
	_, err := f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], "rebase")
	assert.ErrorIs(t, err, ErrBadStackMethod)

	f.gh.asyncFail = fmt.Errorf("GitHub PUT merge-async: HTTP 409 another merge is pending")
	_, err = f.links.MergeStack(context.Background(), f.worker.ID, "acme/widgets", n[2], MergeSquash)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 409")
	assert.Equal(t, db.LinkStateOpen, f.prRec(t, n[0]).State)

	// A chain GitHub will not link is not merged at all.
	f2, n2 := stackFixture(t)
	f2.gh.set(n2[1], func(it *GitHubItem) { it.Draft = true; it.State = "closed" })
	_, err = f2.links.MergeStack(context.Background(), f2.worker.ID, "acme/widgets", n2[2], MergeSquash)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing was merged")
	assert.NotContains(t, strings.Join(f2.gh.called(), "\n"), "merge-async")
}

// A reading keeps where the PR sits in its stack and where a merge landed.
func TestReadingRecordsStackAndWhereAMergeLanded(t *testing.T) {
	f, n := stackFixture(t)
	_, err := f.gh.CreateStack(context.Background(), GitHubRepo{Owner: "acme", Name: "widgets"}, n[:])
	require.NoError(t, err)
	f.advance(time.Minute)
	_, err = f.links.RefreshThread(context.Background(), f.worker.ID, nil)
	require.NoError(t, err)
	k := f.prRec(t, n[1])
	require.NotNil(t, k.Stack)
	assert.Equal(t, db.LinkStack{Number: k.Stack.Number, Position: 2, Size: 3, Base: "main"}, *k.Stack)
	assert.Empty(t, k.MergedInto, "open")

	// Merged alone into the branch below (no stack): it did not reach main.
	f2, n2 := stackFixture(t)
	f2.gh.set(n2[1], func(it *GitHubItem) { it.State = "merged" })
	f2.advance(time.Minute)
	_, err = f2.links.RefreshThread(context.Background(), f2.worker.ID, nil)
	require.NoError(t, err)
	k = f2.prRec(t, n2[1])
	assert.Equal(t, "tp/a", k.MergedInto)
	assert.Equal(t, "main", k.DefaultBranch)
}

func TestGhCLIAsyncMergeAndStacks(t *testing.T) {
	repo := GitHubRepo{Owner: "acme", Name: "widgets"}
	bin, logFile := fakeGH(t, `{"status":"pending","details":{"message":"Merge requested","uuid":"u-1","merge_method":"squash"}}`, 0)
	g := ghCLI{bin: bin}
	res, err := g.MergeAsync(context.Background(), repo, 7, AsyncMergeRequest{Method: "squash"})
	require.NoError(t, err)
	assert.Equal(t, AsyncMerge{Status: AsyncPending, UUID: "u-1", Message: "Merge requested"}, res)
	_, err = g.MergeAsyncResult(context.Background(), repo, 7, "u-1")
	require.NoError(t, err)
	b, _ := os.ReadFile(logFile)
	assert.Contains(t, string(b), "api -X PUT --input - repos/acme/widgets/pulls/7/merge-async")
	assert.Contains(t, string(b), `"merge_method":"squash"`)
	assert.NotContains(t, string(b), `"sha"`, "an unset head is not sent")
	assert.Contains(t, string(b), "api -X GET repos/acme/widgets/pulls/7/merge-async/u-1")

	bin, logFile = fakeGH(t, `{"number":40,"open":true,"base":{"ref":"main"},"pull_requests":[{"number":7,"title":"A","state":"open","head":{"ref":"tp/a"},"base":{"ref":"main"}},{"number":8,"title":"B","state":"closed","merged_at":"2026-12-12T07:55:27Z","head":{"ref":"tp/b"},"base":{"ref":"tp/a"}}]}`, 0)
	st, err := ghCLI{bin: bin}.CreateStack(context.Background(), repo, []int{7, 8})
	require.NoError(t, err)
	assert.Equal(t, 40, st.Number)
	assert.Equal(t, "merged", st.PRs[1].State, "merged_at makes a closed entry merged")
	b, _ = os.ReadFile(logFile)
	assert.Contains(t, string(b), "api -X POST --input - repos/acme/widgets/stacks")
	assert.Contains(t, string(b), `"pull_requests":[7,8]`)

	bin, _ = fakeGH(t, `[]`, 0)
	st, err = ghCLI{bin: bin}.StackOf(context.Background(), repo, 7)
	require.NoError(t, err)
	assert.Nil(t, st, "in no stack")
}

func TestGhCLIReadCarriesTheStack(t *testing.T) {
	bin, _ := fakeGH(t, `{"data":{"rateLimit":{"remaining":4000,"resetAt":"2026-12-13T10:00:00Z"},"repository":{"defaultBranchRef":{"name":"main"},"issueOrPullRequest":{"__typename":"PullRequest","number":8,"url":"u","title":"B","state":"MERGED","isDraft":false,"headRefName":"tp/b","baseRefName":"tp/a","stack":{"number":40,"size":2,"baseRefName":"main"},"stackEntry":{"position":2}}}}}`, 0)
	it, err := ghCLI{bin: bin}.Read(context.Background(), GitHubRepo{Owner: "acme", Name: "widgets"}, 8)
	require.NoError(t, err)
	assert.Equal(t, "main", it.DefaultBranch)
	require.NotNil(t, it.Stack)
	assert.Equal(t, db.LinkStack{Number: 40, Position: 2, Size: 2, Base: "main"}, *it.Stack)
}
