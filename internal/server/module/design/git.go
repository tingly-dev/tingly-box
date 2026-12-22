package design

import (
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	sdk "github.com/tingly-dev/tingly-design/go"
)

// Git is what the editor's Commit and Stages run git with: Projects' own git
// invocation (C locale, no fsmonitor, no prompt, no redirecting variables).
// Which repository a project may use, and that hooks never run, is the Design
// module's rule (tingly-design .design/project-git.md, go-git.md): only the
// project's own, never one around it such as the projects folder or a home
// folder kept in git.
func Git() sdk.GitRunner { return sdk.GitFunc(projectsapp.RunGit) }
