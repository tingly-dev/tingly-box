package project

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// A thread's tools only reach its own checkout's repository, so a PR or issue
// in another repository (a library the change needs first) is opened with
// `gh pr create -R owner/name` by hand. gh prints the new item's URL, which
// is GitHub's own answer, so the item is recorded as one the thread opened,
// with the repository the URL names, once GitHub has been asked about it.
// See .design/github-tools.md, "Opened with gh".

// ghCreateRun is a command line that runs `gh pr create` or `gh issue create`:
// at the start or after a separator, on the command's first line (what
// follows is often a heredoc body, which may say anything).
var ghCreateRun = regexp.MustCompile(`(?:^|[\s;&|(])gh\s+(pr|issue)\s+create(?:\s|$)`)

// githubItemURL is an issue or PR page on github.com.
var githubItemURL = regexp.MustCompile(`https://github\.com/([A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)/([A-Za-z0-9._-]+)/(pull|issues)/(\d{1,7})\b`)

// ghCreated reads what a Bash call that opened an issue or PR with gh made:
// the one item URL of that kind it printed. Output naming several (a create
// chained with `gh pr view` of another item, say) records nothing: which one
// the call made cannot be told. ok is false for any other command or output.
func ghCreated(command, output string) (repo github.Repo, kind string, number int, ok bool) {
	first, _, _ := strings.Cut(command, "\n")
	m := ghCreateRun.FindStringSubmatch(first)
	if m == nil {
		return github.Repo{}, "", 0, false
	}
	want := "issues"
	if m[1] == "pr" {
		want = "pull"
	}
	var u []string
	for _, m := range githubItemURL.FindAllStringSubmatch(output, -1) {
		if m[3] != want {
			continue
		}
		if u != nil && !strings.EqualFold(u[1]+"/"+u[2]+"#"+u[4], m[1]+"/"+m[2]+"#"+m[4]) {
			return github.Repo{}, "", 0, false
		}
		u = m
	}
	if u == nil {
		return github.Repo{}, "", 0, false
	}
	repo, ok = github.RepoOfPath("/" + u[1] + "/" + u[2])
	if !ok {
		return github.Repo{}, "", 0, false
	}
	number, _ = strconv.Atoi(u[4])
	kind = db.LinkIssue
	if want == "pull" {
		kind = db.LinkPR
	}
	return repo, kind, number, true
}

// watchGhCreate remembers a Bash call that runs `gh pr create` or
// `gh issue create`, so its result is read for the item it made.
func (s threadStore) watchGhCreate(t *db.Thread, e engine.Entry) {
	if e.Content != "Bash" || e.RequestID == "" {
		return
	}
	var input struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(e.Payload, &input) != nil {
		return
	}
	first, _, _ := strings.Cut(input.Command, "\n")
	if !ghCreateRun.MatchString(first) {
		return
	}
	s.tally(t.ID, func(tt *turnTally) {
		if tt.ghCreates == nil {
			tt.ghCreates = map[string]string{}
		}
		tt.ghCreates[e.RequestID] = input.Command
	})
}

// recordGhCreate records the item a watched `gh … create` call made, read
// from GitHub (never from the printed URL alone), as one the thread opened.
func (s threadStore) recordGhCreate(t *db.Thread, e engine.Entry) {
	var command string
	s.tally(t.ID, func(tt *turnTally) {
		command = tt.ghCreates[e.RequestID]
		delete(tt.ghCreates, e.RequestID)
	})
	if command == "" || toolResultFailed(e.Payload) {
		return
	}
	repo, kind, number, ok := ghCreated(command, e.Content)
	if !ok {
		return
	}
	l := s.m.linksOrNil()
	if l == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		got, it, err := l.Read(ctx, repo, number)
		if err == nil && got != kind {
			return
		}
		if err == nil {
			_, err = l.Record(t, repo, kind, db.LinkOpened, it)
		}
		if err != nil {
			logrus.WithError(err).Warnf("projects: record %s#%d opened with gh by thread %s", repo.Slug(), number, t.ID)
		}
	}()
}

// toolResultFailed says whether a tool result's payload marks an error.
func toolResultFailed(payload []byte) bool {
	var p struct {
		IsError bool `json:"is_error"`
	}
	return json.Unmarshal(payload, &p) == nil && p.IsError
}
