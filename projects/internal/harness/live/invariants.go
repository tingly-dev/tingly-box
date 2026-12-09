package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Invariants are read from the server after every step of a journey and at
// its end, whatever the journey does. Each is a rule of the Projects
// workflow, named like the in-process harness's (internal/harness
// invariants.go) where they are the same rule:
//
//	wait.has-reason             a thread waiting on the user says what for
//	status.ready-has-commits    a thread is ready for review only with commits
//	status.resolved-consistent  resolved exactly when it has a resolved time
//	status.rests-by-one-rule    a resting thread (ready or idle) is the one
//	                            db.RestingStatus picks
//	report.not-empty            no thread stores an empty report, and the
//	                            coordinator gets no empty thread update (#3087)
//	report.once                 the coordinator gets no more "finished"
//	                            updates about a thread than it made reports
//
// A broken invariant is reported once, with the first step after which it was
// seen.
type invariants struct {
	seen  map[string]bool
	fails []string
}

func (v *invariants) fail(after, rule, format string, args ...any) {
	key := rule + ":" + fmt.Sprintf(format, args...)
	if v.seen == nil {
		v.seen = map[string]bool{}
	}
	if v.seen[key] {
		return
	}
	v.seen[key] = true
	v.fails = append(v.fails, fmt.Sprintf("invariant %s after %s: %s", rule, after, fmt.Sprintf(format, args...)))
}

// liveThread is what the threads endpoint says, read into the stored shape so
// db.RestingStatus can judge it.
func (p *projects) liveThreads(ctx context.Context) ([]db.Thread, error) {
	var out struct {
		Threads []db.Thread `json:"threads"`
	}
	_, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID+"/threads", nil, &out)
	return out.Threads, err
}

// check reads the server once and records what is broken; after names the
// step just done ("step 3 say ..." or "the end").
func (v *invariants) check(ctx context.Context, p *projects, after string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ths, err := p.liveThreads(ctx)
	if err != nil {
		return // the step's own error says what is wrong with the server
	}
	reports := map[string]int{}
	for i := range ths {
		th := &ths[i]
		name := quote(th.Title)
		if th.Status == db.ThreadWaiting && strings.TrimSpace(th.WaitReason) == "" {
			v.fail(after, "wait.has-reason", "%s is waiting with no reason", name)
		}
		if th.Status == db.ThreadReady && th.Branch != "" && th.CommitsAhead == 0 {
			v.fail(after, "status.ready-has-commits", "%s is ready with no commits", name)
		}
		if (th.Status == db.ThreadResolved) != (th.ResolvedAt != nil) {
			v.fail(after, "status.resolved-consistent", "%s is %s with resolved time %v", name, th.Status, th.ResolvedAt)
		}
		if (th.Status == db.ThreadReady || th.Status == db.ThreadIdle) && th.Status != db.RestingStatus(th) {
			v.fail(after, "status.rests-by-one-rule", "%s is %s but rests %s", name, th.Status, db.RestingStatus(th))
		}
		evs, err := p.events(ctx, th.ID)
		if err != nil {
			continue
		}
		for _, e := range evs {
			if e.Kind != db.EvReport {
				continue
			}
			if strings.TrimSpace(e.Content) == "" {
				v.fail(after, "report.not-empty", "%s stored an empty report", name)
				continue
			}
			reports[th.ID]++
		}
	}
	main, err := p.events(ctx, p.project.MainThreadID)
	if err != nil {
		return
	}
	updates := map[string]int{}
	for _, e := range main {
		if e.Kind != db.EvThreadUpdate {
			continue
		}
		var pl struct {
			ThreadID string `json:"thread_id"`
			Kind     string `json:"kind"`
		}
		_ = json.Unmarshal([]byte(e.Payload), &pl)
		// Only a finished turn's report is held to these: a stall, a GitHub
		// event or a notification is an update with no report behind it.
		if pl.Kind != "finished" {
			continue
		}
		if strings.TrimSpace(e.Content) == "" {
			v.fail(after, "report.not-empty", "the coordinator got an empty thread update (thread %s)", short(pl.ThreadID))
		}
		if pl.ThreadID != "" {
			updates[pl.ThreadID]++
		}
	}
	ids := make([]string, 0, len(updates))
	for id := range updates {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if n := updates[id]; n > reports[id] {
			v.fail(after, "report.once", "the coordinator got %d updates about thread %s, which made %d reports", n, short(id), reports[id])
		}
	}
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
