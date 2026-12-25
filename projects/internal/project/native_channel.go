package project

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Claude Code lets sessions on one machine message each other (ListAgents and
// SendMessage over a per-session socket). A Projects session may not use that:
// the registry is the whole config dir, so a thread would reach other
// projects and the user's own terminal sessions, and the turn it starts in the
// receiver is invisible to Projects and carries no trust label. Threads reach
// their coordinator with notify_coordinator instead. See
// .design/thread-coordinator-channel.md.
const (
	toolSendMessage = "SendMessage"
	toolListAgents  = "ListAgents"
)

// subagentTarget is what SendMessage's `to` looks like when it continues one of
// the session's own subagents: the agentId the Agent tool printed. A session
// name never matches (it is the working directory's name or --name).
var subagentTarget = regexp.MustCompile(`^a[0-9a-f]{16}$`)

// Every Projects session has the native channel closed
// (SessionConfig.Isolated): nothing can start a hidden turn in it, ListAgents
// is denied, and SendMessage asks, so the approval prompt (sendMessageAllowed)
// answers and the model can still continue its own subagents, which the Agent
// tool tells it to do with this tool.

// sendMessageAllowed answers a SendMessage that reached the approval prompt:
// only a message to a subagent of the session. The reason names the tool to
// use instead.
func sendMessageAllowed(input map[string]any) (bool, string) {
	to, _ := input["to"].(string)
	if subagentTarget.MatchString(to) {
		return true, ""
	}
	return false, "SendMessage may only continue one of your own subagents (its agentId, from the Agent tool's result). To reach the coordinator use notify_coordinator; other sessions cannot be messaged from a project."
}

// coordinatorSettings writes the settings file of a project's coordinator
// session, rendered by its agent (render): the profile's settings, if the
// project has one, plus the closed native channel and Read over the project's
// own files. The coordinator has no other settings file.
func (l Layout) coordinatorSettings(render func(agentboot.SessionConfig) ([]byte, error), p *db.Project, profile string) (string, error) {
	out, err := render(agentboot.SessionConfig{Base: profile, Isolated: true, Readable: coordinatorReadRoots(l, p)})
	if err != nil {
		return profile, err
	}
	path := filepath.Join(l.Dir(p.ID), "coordinator.settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return profile, err
	}
	return path, utils.WriteFileIfChanged(path, out, 0o644)
}

// coordinatorReadRoots are where the coordinator may Read without asking: the
// project's own folder (library, memory, thread workspaces) and the
// directories the project works in.
func coordinatorReadRoots(l Layout, p *db.Project) []string {
	roots := []string{l.Dir(p.ID)}
	for _, r := range p.Repos {
		if r.Path != "" {
			roots = append(roots, r.Path)
		}
	}
	return roots
}

// The coordinator may Read under each of these roots in every permission mode
// (SessionConfig.Readable). A Read anywhere else reaches the approval prompt,
// which refuses it (coordinatorPrompter), so the coordinator reads the
// project's files and nothing else on the machine.
