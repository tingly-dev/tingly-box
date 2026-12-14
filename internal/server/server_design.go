package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/server/module/design"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func (s *Server) mountDesign(ctx context.Context) {
	// The single-admin adapter cannot infer tenant identity under custom auth.
	if s.config == nil || s.config.ConfigDir == "" || s.customUserAuthMiddleware != nil {
		return
	}
	root := filepath.Join(s.config.ConfigDir, "design-projects")
	if err := os.MkdirAll(root, 0700); err != nil {
		logrus.WithError(err).Warn("Design workspace unavailable")
		return
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		logrus.Warn("Invalid Design workspace root")
		return
	}
	h, err := design.New(root, s.config.GetUserToken)
	if err != nil {
		logrus.WithError(err).Warn("Design workspace unavailable")
		return
	}
	context.AfterFunc(ctx, func() { h.Close() })
	enabled := func() bool { return s.config.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign) }
	serve := func(c *gin.Context) {
		if !enabled() {
			c.AbortWithStatus(http.StatusForbidden)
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
