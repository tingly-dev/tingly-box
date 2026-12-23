package project

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// ConfigRefreshTimeout bounds one pass over every resident session.
const ConfigRefreshTimeout = 30 * time.Second

// RefreshConfigs brings every resident Claude Code process to the host's
// current configuration without waiting for its next turn: a changed model,
// permission mode or permission rules are pushed live, and a change only a
// fresh process can read (env, gateway, a profile's remaining settings, MCP)
// closes an idle process with no background work, or is left for the next
// turn's launch to restart. A session with no process needs nothing: its next
// launch already builds from the current configuration.
//
// The host calls it when it notices the agent configuration changed — an
// applied Claude Code setting, a saved profile or rule.
func (s *Service) RefreshConfigs(ctx context.Context) {
	s.Threads.configRefreshMu.Lock()
	defer s.Threads.configRefreshMu.Unlock()

	projects, err := s.Store.ListProjects("", false)
	if err != nil {
		logrus.WithError(err).Debug("projects: cannot list projects for a configuration refresh")
		return
	}
	for i := range projects {
		if ctx.Err() != nil {
			return
		}
		p := &projects[i]
		folder := p.Type == db.ProjectFolder
		threads, err := s.Store.ListThreads(p.ID)
		if err != nil {
			continue
		}
		for j := range threads {
			s.Threads.refreshLaunchOf(ctx, p, &threads[j], folder)
		}
		s.Threads.refreshCoordinator(ctx, p)
	}
}

// RefreshConfigsAsync is RefreshConfigs in the background, one pass at a time:
// a call while a pass is running asks for one more pass at its end instead of
// queueing a second, so a burst of config saves does not drive the sessions
// repeatedly. It returns at once.
func (s *Service) RefreshConfigsAsync() {
	s.refreshMu.Lock()
	if s.refreshRunning {
		s.refreshAgain = true
		s.refreshMu.Unlock()
		return
	}
	s.refreshRunning = true
	s.refreshMu.Unlock()

	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), ConfigRefreshTimeout)
			s.RefreshConfigs(ctx)
			cancel()

			s.refreshMu.Lock()
			if !s.refreshAgain {
				s.refreshRunning = false
				s.refreshMu.Unlock()
				return
			}
			s.refreshAgain = false
			s.refreshMu.Unlock()
		}
	}()
}

// refreshLaunchNow applies a thread's configuration after a setting of its
// own changed. It waits for the live control, so a page that just saved a
// mode or model knows the running process took it; when the change needs a
// restart it only closes an idle process, so it stays quick. A failure leaves
// the change to the next turn, which builds the same launch.
func (m *Threads) refreshLaunchNow(threadID string) {
	ctx, cancel := context.WithTimeout(context.Background(), ConfigRefreshTimeout)
	defer cancel()
	m.configRefreshMu.Lock()
	defer m.configRefreshMu.Unlock()
	m.refreshLaunch(ctx, threadID)
}

// refreshLaunch rebuilds and applies id's launch configuration. It costs
// nothing when the session has no resident process.
func (m *Threads) refreshLaunch(ctx context.Context, threadID string) {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return
	}
	if m.isCoordinator(threadID) {
		m.refreshCoordinator(ctx, p)
		return
	}
	m.refreshLaunchOf(ctx, p, t, p.Type == db.ProjectFolder)
}

// refreshLaunchOf is refreshLaunch for a thread and project already read.
func (m *Threads) refreshLaunchOf(ctx context.Context, p *db.Project, t *db.Thread, folder bool) {
	if t.ArchivedAt != nil || m.stateOf(t.ID).Process == engine.ProcessNone {
		return
	}
	// A profile that is gone would make turnLaunch mark the thread failed (the
	// right answer for its next turn, not for a background refresh of a turn
	// that may be running): skip it here and leave that to the next turn.
	if profile := threadProfile(p, t, folder); profile != "" && !m.Launchable(profile) {
		logrus.WithField("thread_id", t.ID).Debug("projects: skip a configuration refresh; the thread's profile is unavailable")
		return
	}
	_, opts, err := m.turnLaunch(ctx, t.ID, t, p, folder)
	if err != nil {
		logrus.WithError(err).WithField("thread_id", t.ID).Debug("projects: cannot rebuild a thread's launch for a configuration refresh")
		return
	}
	got, err := m.engine.RefreshConfig(m.sessionOf(t.ID), opts)
	logRefreshResult("thread", "thread_id", t.ID, got, err)
}

// refreshCoordinator applies the project's current configuration to its
// resident coordinator process.
func (m *Threads) refreshCoordinator(ctx context.Context, p *db.Project) {
	c := m.coord
	if c == nil || c.tools == nil || p.MainThreadID == "" {
		return
	}
	main, err := m.store.GetThread(p.MainThreadID)
	if err != nil || main.SessionID == "" {
		return
	}
	if c.engine.State(main.SessionID).Process == engine.ProcessNone {
		return
	}
	config, err := c.tools.config(main.ID)
	if err != nil {
		return
	}
	opts, err := c.launchOptions(ctx, p, config)
	if err != nil {
		logrus.WithError(err).WithField("project_id", p.ID).Debug("projects: cannot rebuild the coordinator launch for a configuration refresh")
		return
	}
	got, err := c.engine.RefreshConfig(main.SessionID, opts)
	logRefreshResult("coordinator", "project_id", p.ID, got, err)
}

// logRefreshResult reports what one resident session's refresh did.
func logRefreshResult(noun, field, value string, got engine.ConfigRefresh, err error) {
	if err != nil {
		logrus.WithError(err).WithField(field, value).Warn("projects: cannot apply the changed configuration to a running " + noun)
		return
	}
	if got != engine.ConfigUnchanged && got != engine.ConfigNoProcess {
		logrus.WithFields(logrus.Fields{field: value, "refresh": got}).Info("projects: applied a configuration change to a resident " + noun)
	}
}
