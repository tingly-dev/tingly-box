package project

import (
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// linksNote is the short form of a thread's links for a line in a list:
// ` prs=#12(open checks=failing) issues=#3(open)`; empty when there are none.
// Links in several repositories are named with theirs (acme/app#12).
func linksNote(ls []db.ThreadLink) string {
	var prs, issues []string
	for _, k := range ls {
		s := fmt.Sprintf("%s(%s", links.Ref(k, ls), k.State)
		if k.Draft {
			s += " draft"
		}
		if k.State == db.LinkStateOpen && k.Kind == db.LinkPR {
			if k.CI != "" && k.CI != "none" {
				s += " checks=" + k.CI
			}
			if k.MergeState != "" && k.MergeState != "unknown" {
				s += " merge=" + k.MergeState
			}
		}
		s += ")"
		if k.Kind == db.LinkPR {
			prs = append(prs, s)
		} else {
			issues = append(issues, s)
		}
	}
	var out string
	if len(prs) > 0 {
		out += " prs=" + strings.Join(prs, ",")
	}
	if len(issues) > 0 {
		out += " issues=" + strings.Join(issues, ",")
	}
	return out
}

// linksDetail lists a thread's links one per line, with how old each reading
// is, for get_thread.
func linksDetail(ls []db.ThreadLink, now time.Time) string {
	var b strings.Builder
	for _, k := range ls {
		fmt.Fprintf(&b, "- %s %s %q %s state=%s role=%s", k.Kind, links.Ref(k, ls), utils.Clip(k.Title, 120), k.URL, k.State, k.Role)
		if k.Head != "" {
			fmt.Fprintf(&b, " branch=%s→%s", k.Head, k.Base)
		}
		if k.Kind == db.LinkPR && k.State == db.LinkStateOpen {
			fmt.Fprintf(&b, " draft=%t checks=%s merge=%s", k.Draft, links.OrUnread(k.CI), links.OrUnread(k.MergeState))
		}
		fmt.Fprintf(&b, " read %s ago", now.Sub(k.RefreshedAt).Round(time.Minute))
		if k.LastError != "" {
			fmt.Fprintf(&b, " (the last refresh failed: %s)", utils.Clip(k.LastError, 120))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// newLinks is NewLinks with the approvals naming the tools by their Projects
// MCP rule (githubToolRule).
func newLinks(store *db.Store, gh github.Client, changed func(threadID string)) *links.Service {
	l := links.New(store, gh, changed)
	l.ToolRule = githubToolRule
	return l
}
