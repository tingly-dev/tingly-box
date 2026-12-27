package project

import (
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// librarySharedDir is the project library, the shared upload directory, as
// a place a thread reads and writes without asking in every permission mode,
// with the sentences the agent's own safety review (Claude Code's auto-mode
// classifier) reads, so it stops denying a copy into it.
func librarySharedDir(library string) agentboot.SharedDir {
	return agentboot.SharedDir{
		Path:   library,
		About:  "The project library " + library + " is the shared upload directory of this project: users' uploads and the files threads send to the conversation live there, and it is meant to be written to.",
		Writes: "Creating, writing, copying or moving files into " + library + " (the shared upload directory) is allowed; it is how a thread saves an artifact such as a screenshot or report to send to the user.",
	}
}

// threadOutputDir is where a thread saves what it wants to show the user.
func threadOutputDir(l Layout, p *db.Project, t *db.Thread) string {
	return l.OutputDir(p.ID, utils.Slugify(t.Title))
}

// ArtifactGuidance tells a thread where to put files it wants the user to see:
// send_file only reads from the working directory and the library, and writes
// to the library are pre-approved while copies in from elsewhere (/tmp) are not.
func ArtifactGuidance(l Layout, p *db.Project, t *db.Thread) string {
	return "Do not use /tmp: your TMPDIR is " + l.TmpDir(p.ID, t.ID) + " (inside the project library, writable, removed when the thread is resolved); put scratch files there, and send_file can send them from there without a copy. " +
		"Save screenshots, reports and any other file you want to show the user directly under " + threadOutputDir(l, p, t) +
		" (the shared upload directory; writing there is pre-approved), not in /tmp, then pass that path to send_file. send_file only accepts files inside your working directory or the project library " + l.LibraryDir(p.ID) + "."
}

// setEnv sets key=value pairs (alternating) in env, replacing existing entries
// of the same key, without changing the slice passed in.
func setEnv(env []string, kv ...string) []string {
	out := make([]string, 0, len(env)+len(kv)/2)
	set := map[string]bool{}
	for i := 0; i+1 < len(kv); i += 2 {
		set[kv[i]] = true
	}
	for _, e := range env {
		if k, _, ok := strings.Cut(e, "="); ok && set[k] {
			continue
		}
		out = append(out, e)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, kv[i]+"="+kv[i+1])
	}
	return out
}
