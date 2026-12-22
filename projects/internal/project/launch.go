package project

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Optional Host capabilities for folder sessions. A host implements them on
// the same value it passes as Host; Projects type-asserts, so a host without
// them (the standalone binary) keeps compiling and gets the generic behaviour.

// Launcher routes a folder session's turns by a profile the host names
// (Tingly Box: a Claude Code profile). Projects treats profiles as opaque.
type Launcher interface {
	// LaunchEnv is the environment and settings file a session's turn runs
	// Claude Code with under profile ("" for the host's default routing).
	LaunchEnv(ctx context.Context, profile string) (env []string, settingsPath string, err error)
	// CheckLaunch rejects a profile and model the host cannot run, so the
	// mistake shows on the request rather than as a fallback on the next turn.
	CheckLaunch(ctx context.Context, profile, model string) error
}

// MCPLauncher supplies the host's MCP configuration for a Claude Code profile
// ("" for the host's default launch). A blank path means there is no available
// MCP connection.
type MCPLauncher interface {
	LaunchMCP(ctx context.Context, profile string) (path string, err error)
}

// Handoffer names the program that starts Claude Code in a terminal the way
// the host's turns do under profile, when that is not plain `claude`. Projects
// adds the session, its model and the folder, quoted for the user's shell.
type Handoffer interface {
	HandoffLaunch(profile string) []string
}

// Errors for launch settings and handoff.
var (
	ErrNoProfiles = errors.New("this server has no launch profiles")
	ErrBusy       = errors.New("stop or wait for the current turn first")
)

// folderThread loads a thread of a folder project, whose launch profile is
// supplied by the host rather than the project's shared environment.
func (m *Threads) folderThread(id string) (*db.Thread, error) {
	t, err := m.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if !m.isFolder(t.ProjectID) {
		return nil, ErrNotFolderProject
	}
	return t, nil
}

// Launchable reports whether a session can launch under profile: the
// default always, a named one when the host has it.
func (m *Threads) Launchable(profile string) bool {
	if profile == "" {
		return true
	}
	l, ok := m.env.(Launcher)
	return ok && l.CheckLaunch(context.Background(), profile, "") == nil
}

// SetProfile sets the profile the session's next turn launches with. A model
// the new profile cannot run is cleared rather than refused.
func (m *Threads) SetProfile(ctx context.Context, id, profile string) (*db.Thread, error) {
	profile = strings.TrimSpace(profile)
	t, err := m.folderThread(id)
	if err != nil {
		return nil, err
	}
	model := t.Model
	if profile != "" {
		l, ok := m.env.(Launcher)
		if !ok {
			return nil, ErrNoProfiles
		}
		if err := l.CheckLaunch(ctx, profile, ""); err != nil {
			return nil, err
		}
		if model != "" && l.CheckLaunch(ctx, profile, model) != nil {
			model = ""
		}
	}
	out, err := m.update(id, func(t *db.Thread) { t.Profile, t.Model = profile, model })
	if err == nil {
		m.addEvent(out, &db.ThreadEvent{Kind: db.EvSystem, Content: "profile: " + orDefault(profile)})
		// A profile is a launch-time setting: apply it now (the engine closes
		// an idle process, or leaves the next turn to restart it).
		m.refreshLaunchNow(id)
	}
	return out, err
}

// ResetThreadModels publishes the reset before another update can publish a
// worker snapshot. Preview only reads the store and needs no event ordering.
func (m *Threads) ResetThreadModels(id string, confirm *db.ThreadModelReset) (db.ThreadModelReset, error) {
	if confirm == nil {
		return m.store.ResetThreadModels(id, nil)
	}
	m.launchMu.Lock()
	defer m.launchMu.Unlock()
	result, err := m.store.ResetThreadModels(id, confirm)
	if err == nil && result.Affected > 0 {
		m.hub.Publish(Event{Type: EventThreadModelsReset, ProjectID: id})
	}
	return result, err
}

// SetWorkerProfile selects a profile for a project worker. inherit copies the
// project's current profile and model onto it again (a reset, not a link).
func (m *Threads) SetWorkerProfile(ctx context.Context, id, profile string, inherit bool) (*db.Thread, error) {
	t, err := m.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if m.isFolder(t.ProjectID) || t.Agent == db.AgentLLM {
		return nil, errors.New("not a project worker")
	}
	profile = strings.TrimSpace(profile)
	if !inherit && profile != "" {
		l, ok := m.env.(Launcher)
		if !ok {
			return nil, ErrNoProfiles
		}
		if err := l.CheckLaunch(ctx, profile, ""); err != nil {
			return nil, err
		}
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	out, err := m.updateWith(id, m.store.SaveWorkerLaunch, func(t *db.Thread) {
		if inherit {
			profile = p.ThreadProfile
			t.ModelOverride = p.ThreadModel
		} else {
			t.ModelOverride = ""
		}
		t.ProfileOverride = &profile
	})
	if err == nil {
		m.refreshLaunchNow(id)
	}
	return out, err
}

// A nil profile and empty model together mark a reset worker. A pinned
// empty profile instead means the connection, even if the project changes.
func workerLaunch(p *db.Project, t *db.Thread) (string, string) {
	if t.ProfileOverride != nil {
		return *t.ProfileOverride, t.ModelOverride
	}
	if t.ModelOverride != "" {
		return "", t.ModelOverride
	}
	return p.ThreadProfile, p.ThreadModel
}

func threadProfile(p *db.Project, t *db.Thread, folder bool) string {
	if folder {
		return t.Profile
	}
	profile, _ := workerLaunch(p, t)
	return profile
}

// SetModel sets the model the thread's next turn asks for. Empty is the
// default model of the thread's profile (the connection's when it has none).
func (m *Threads) SetModel(ctx context.Context, id, model string) (*db.Thread, error) {
	model = strings.TrimSpace(model)
	t, err := m.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if t.Agent == db.AgentLLM {
		return nil, errors.New("not available on a project's main thread; use the project's own settings")
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	folder := p.Type == db.ProjectFolder
	// Validate the exact profile being pinned, under the row lock.
	save := func(current *db.Thread) error {
		if l, ok := m.env.(Launcher); ok && model != "" {
			if err := l.CheckLaunch(ctx, threadProfile(p, current, folder), model); err != nil {
				return err
			}
		}
		if folder {
			return m.store.SaveThread(current)
		}
		return m.store.SaveWorkerLaunch(current)
	}
	out, err := m.updateWith(id, save, func(t *db.Thread) {
		if folder {
			t.Model = model
		} else {
			profile, _ := workerLaunch(p, t)
			t.ProfileOverride = &profile
			t.ModelOverride = model
		}
	})
	if err == nil {
		m.addEvent(out, &db.ThreadEvent{Kind: db.EvSystem, Content: "model: " + orDefault(model)})
		// The model is a live control (it takes effect from the next turn):
		// push it now so that turn asks for it.
		m.refreshLaunchNow(id)
	}
	return out, err
}

// SetEffort configures the thread's next turn; empty is the endpoint's default.
// The project's defaults are never changed or consulted.
func (m *Threads) SetEffort(id, effort string) (*db.Thread, error) {
	effort = strings.TrimSpace(effort)
	if !ValidEffort(effort) {
		return nil, errors.New("invalid effort level")
	}
	t, err := m.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if t.Agent == db.AgentLLM {
		return nil, ErrNotWorker
	}
	return m.update(id, func(t *db.Thread) { t.EffortOverride = effort })
}

// Handoff releases a session so it can go on in a terminal, and returns the
// command that does it. The resident process is closed first: two processes
// writing one Claude session file corrupt it. A turn in flight is refused
// rather than killed; a message sent here afterwards starts it again.
func (m *Threads) Handoff(id string) (string, error) {
	lock := m.lifecycleLock(id)
	lock.Lock()
	defer lock.Unlock()
	// A message sent while the process was closing waited for it.
	defer m.next(id)
	t, err := m.store.GetThread(id)
	if err != nil {
		return "", err
	}
	if m.Running(id) {
		return "", ErrBusy
	}
	if t.ForkFrom != "" {
		return "", ErrForkPending
	}
	if err := m.engine.Release(m.sessionOf(id)); errors.Is(err, engine.ErrBusy) {
		return "", ErrBusy
	} else if err != nil {
		return "", err
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return "", err
	}
	profile, model := t.Profile, t.Model
	if p.Type != db.ProjectFolder {
		profile, model = workerLaunch(p, t)
	}
	argv := []string{"claude"}
	if h, ok := m.env.(Handoffer); ok {
		argv = h.HandoffLaunch(profile)
	}
	argv = append(argv, "--resume", t.SessionID)
	if model != "" {
		argv = append(argv, "--model", model)
	}
	effort := t.EffortOverride
	if effort != "" {
		argv = append(argv, "--effort", effort)
	}
	return terminalCommand(runtime.GOOS, t.Cwd, argv), nil
}

// terminalCommand runs argv in dir, written for the shell a person pastes
// into: PowerShell on Windows, a POSIX shell elsewhere.
func terminalCommand(goos, dir string, argv []string) string {
	words := make([]string, len(argv))
	if goos == "windows" {
		for i, a := range argv {
			words[i] = powerShellQuote(a)
		}
		return "Set-Location -LiteralPath " + powerShellQuote(dir) + "; & " + strings.Join(words, " ")
	}
	for i, a := range argv {
		words[i] = shellWord(a)
	}
	return "cd " + ShellQuote(dir) + " && " + strings.Join(words, " ")
}

// ShellQuote single-quotes s for a POSIX shell.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellWord leaves plain words (flags, subcommands) bare and quotes the rest.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=@") == "" {
		return s
	}
	return ShellQuote(s)
}

// powerShellQuote single-quotes s for PowerShell, where a quote doubles.
func powerShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func orDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}
