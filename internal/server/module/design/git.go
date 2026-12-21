package design

import (
	sdk "github.com/tingly-dev/tingly-design/go"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
)

// Git is what the editor's Commit and Stages run git with: Projects' own git
// invocation (C locale, no fsmonitor, no prompt, no redirecting variables).
// Which repository a project may use, and that hooks never run, is the Design
// module's rule (tingly-design .design/go-git.md): only one inside the
// projects folder or the project's own folder, never a parent such as a home
// folder kept in git.
func Git() sdk.GitRunner { return sdk.GitFunc(projectsapp.RunGit) }
