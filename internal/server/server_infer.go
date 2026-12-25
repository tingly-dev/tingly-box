package server

import (
	"context"
	"log"
	"path/filepath"

	"github.com/sirupsen/logrus"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
)

// startInfer opens the in-process Infer service when config.json has an
// `infer` section with models, and hands it to the client pool so Infer
// providers (infer://local) dispatch to it (.design/infer-extension.md).
// Models that fail to resolve are logged and left out; the rest serve.
func (s *Server) startInfer(cfg *serverconfig.Config) {
	if !cfg.Infer.Enabled() {
		return
	}
	svc := infersvc.NewService(cfg.Infer, filepath.Join(cfg.ConfigDir, "infer"))
	if err := svc.Start(context.Background()); err != nil {
		logrus.WithError(err).Error("Infer is configured but failed to start")
	}
	for _, st := range svc.States() {
		if st.Error != "" {
			logrus.WithField("model", st.ID).Warnf("Infer model not serving: %s", st.Error)
		}
	}
	s.infer = svc
	s.clientPool.SetInferEngine(svc)
	logrus.Infof("Infer ready with %d model(s)", len(svc.IDs()))
}

func (s *Server) stopInfer() {
	if s.infer == nil {
		return
	}
	if err := s.infer.Close(); err != nil {
		log.Printf("Infer close: %v", err)
	} else {
		log.Println("Infer stopped")
	}
	s.infer = nil
}
