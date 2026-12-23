package project

import (
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

const permissionModeAuto = "auto"

// autoGitRules are the permission rules for the commands a worker needs to hand its work over for
// auto mode, whose classifier otherwise denies them with no way for the user
// to approve (the denial never reaches the approval prompt):
//
//   - pushing the thread's own branch is allowed, so it never asks;
//   - the commands that publish or land work on the user's behalf (a pull
//     request, an issue, a merge), and pushes the thread has no business
//     making by hand (to the base branch, forced, deleting), always ask, so
//     the user can tap Allow in the chat or the web. The thread's route for
//     any other branch and for a rebased one is create_pr (head, force): it
//     pushes what is the thread's own and puts the rest to the user itself,
//     as an approval card, since a permission rule cannot see a tool's
//     arguments (see approval.go).
//
// Rules are checked deny, ask, then allow, and run before the classifier. A
// blanket `git push *` ask would therefore also catch the allowed own-branch
// push, which is why pushes are asked by shape and not as a whole; any other
// push is left to the classifier.
func autoGitRules(p *db.Project, t *db.Thread) (allow, ask []string) {
	if threadPermissionMode(p, t) != permissionModeAuto {
		return nil, nil
	}
	if ruleSafe(t.Branch) {
		for _, flags := range []string{"", "-u ", "--set-upstream "} {
			allow = append(allow, "Bash(git push "+flags+"origin "+t.Branch+")")
		}
	}
	ask = []string{
		"Bash(gh pr create)", "Bash(gh pr create *)",
		"Bash(gh pr merge)", "Bash(gh pr merge *)",
		"Bash(gh issue create)", "Bash(gh issue create *)",
		"Bash(git push --force *)", "Bash(git push -f *)", "Bash(git push --force-with-lease *)",
		"Bash(git push * --force*)", "Bash(git push * -f)", "Bash(git push --delete *)", "Bash(git push * --delete *)",
	}
	for _, base := range []string{t.BaseBranch, "main", "master"} {
		if ruleSafe(base) {
			ask = append(ask, "Bash(git push origin "+base+")", "Bash(git push origin "+base+" *)")
		}
	}
	return allow, ask
}

// ruleSafe reports whether name can sit inside a permission rule's
// parentheses as written.
func ruleSafe(name string) bool {
	return name != "" && !strings.ContainsAny(name, "()*? \t\n")
}

// GitHubAccess values of db.Project.ThreadGitHubAccess. Empty is allow.
const (
	GitHubAsk   = "ask"
	GitHubAllow = "allow"
)

// builtinToolsServer is the Projects MCP server; builtinToolsRule is the
// permission rule that names every tool of it, the ones added later included.
const (
	builtinToolsServer = "tingly-projects"
	builtinToolsRule   = "mcp__" + builtinToolsServer
)

// githubToolRule is the permission rule that names one of the Projects tools.
func githubToolRule(tool string) string { return builtinToolsRule + "__" + tool }

// The Projects tools a thread is offered (see .design/github-tools.md) are
// Tingly Box's own: a person who gave the thread work expects them to run, so
// the whole server is allowed without a card in every permission mode
// (SessionConfig.HostTools). Claude's own tools keep following the mode.
//
// Whether a GitHub tool's call needs the user is not a rule: the tool decides
// it from the project's GitHub settings and asks on its own card
// (Links.gate), which can name what the call does and holds in every
// permission mode. A rule on the tool's name would only add a second card.
// Nothing here touches the Bash rules: `gh pr create`, `gh pr merge` and
// `gh issue create` stay on the ask list of autoGitRules.
