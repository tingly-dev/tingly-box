package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/server/module/design"
	projectsmodule "github.com/tingly-dev/tingly-box/internal/server/module/projects"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Use the installed Tingly-Design app's managed projects, not its config
// or external links. No per-instance or environment overrides in TB.
func (s *Server) openDesign(ctx context.Context) (*design.Workspace, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := home
	for _, part := range []string{".tingly-design", "projects"} {
		root = filepath.Join(root, part)
		if err := os.Mkdir(root, 0700); err != nil && !os.IsExist(err) {
			return nil, err
		}
		info, err := os.Lstat(root)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, &os.PathError{Op: "open", Path: root, Err: os.ErrInvalid}
		}
	}
	// The editor's built-in agent runs Claude Code through Agent Boot and
	// this gateway, as Projects threads do; its cwd is the project folder.
	agents := s.designAgents
	if agents == nil {
		var err error
		if agents, err = agentboot.NewAgentService(agentboot.DefaultConfig()); err != nil {
			return nil, err
		}
		agents.RegisterAgent(agentboot.AgentTypeClaude, claude.NewAgentWithConfig(claude.DefaultConfig()))
	}
	agent, err := design.NewAgent(root, agents, projectsmodule.NewHost(s.config).ThreadEnv)
	if err != nil {
		return nil, err
	}
	h, err := design.New(root, s.config.GetUserToken, agent)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { h.Close() })
	return h, nil
}

func (s *Server) mountDesign(ctx context.Context) {
	// The single-admin adapter cannot infer tenant identity under custom auth.
	if s.config == nil || s.customUserAuthMiddleware != nil {
		return
	}
	// Leave the user's home untouched until Design is enabled.
	open := sync.OnceValues(func() (*design.Workspace, error) { return s.openDesign(ctx) })
	enabled := func() bool { return s.config.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign) }
	serve := func(c *gin.Context) {
		if !enabled() {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		h, err := open()
		if err != nil {
			logrus.WithError(err).Warn("Design workspace unavailable")
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		// Recheck long-lived event streams when another tab turns Design off.
		if c.Request.Method == http.MethodGet && strings.HasSuffix(c.Request.URL.Path, "/events") {
			stream, cancel := context.WithCancel(c.Request.Context())
			defer cancel()
			go func() {
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-stream.Done():
						return
					case <-ticker.C:
						if !enabled() {
							cancel()
							return
						}
					}
				}
			}()
			c.Request = c.Request.WithContext(stream)
		}
		h.ServeHTTP(c.Writer, c.Request)
	}
	s.engine.POST(design.Prefix+"/session", s.getUserAuthMiddleware(), serve)
	s.engine.Any(design.Prefix+"/api/*path", serve)
}
