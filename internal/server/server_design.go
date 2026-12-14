//go:build design

package server

import (
	"context"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/server/module/design"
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
	s.engine.POST(design.Prefix+"/session", s.getUserAuthMiddleware(), gin.WrapH(h))
	s.engine.Any(design.Prefix+"/api/*path", gin.WrapH(h))
}
