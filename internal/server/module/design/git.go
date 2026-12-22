package design

import (
	"context"

	sdk "github.com/tingly-dev/tingly-design/go"
)

// Git is what the editor's Commit and Stages run git with: the module's own
// command runner, never taking index.lock for a status probe
// (--no-optional-locks), which would fail a commit made meanwhile in a
// terminal or the standalone app. Which repository a project may use, and that
// hooks never run, is the Design module's rule (tingly-design
// .design/project-git.md, go-git.md): only the project's own, never one around
// it such as the projects folder or a home folder kept in git.
func Git() sdk.GitRunner {
	run := sdk.CommandGit()
	return sdk.GitFunc(func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		return run.Git(ctx, dir, append([]string{"--no-optional-locks"}, args...)...)
	})
}
