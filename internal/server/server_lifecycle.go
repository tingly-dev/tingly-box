package server

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/tingly-dev/tingly-box/internal/protocolserver"

	"github.com/gin-gonic/gin"
	"github.com/pkg/browser"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/server/module/codeximport"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/worker/quotawindow"
	"github.com/tingly-dev/tingly-box/pkg/network"
	"github.com/tingly-dev/tingly-box/vmodel/virtualserver"
)

// Start starts the HTTP server
func (s *Server) Start(port int) error {
	// Start token refresher background goroutine
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if s.oauthRefresher != nil {
		go s.oauthRefresher.Start(ctx)
		log.Println("OAuth token auto-refresh started")
	}

	// Start provider quota auto-refresh
	if s.quotaManager != nil {
		s.quotaManager.StartAutoRefresh(ctx)
		log.Println("Provider quota auto-refresh started")
	}

	// Hourly tiny request to each OAuth provider keeps quota windows moving
	if s.probeE2e != nil {
		qctx, qcancel := context.WithCancel(context.Background())
		s.quotaWindowStop = qcancel
		go quotawindow.Run(qctx, s.probeE2e, s.config)
	}

	// Start configuration watcher
	if s.watcher != nil {
		if err := s.watcher.Start(); err != nil {
			logrus.Debugf("Failed to start config watcher: %v", err)
		} else {
			log.Println("Configuration hot-reload enabled")
		}
	}

	// Start remote coder service (auto-start by default)
	if err := s.StartRemoteCoder(); err != nil {
		logrus.WithError(err).Warn("Failed to auto-start remote-coder")
	} else {
		logrus.Info("Remote-coder auto-start initiated")
	}

	s.listenPort = port
	addr := fmt.Sprintf("%s:%d", s.host, port)
	s.httpServer = &http.Server{
		Addr:              addr,
		Handler:           s.engine,
		ReadHeaderTimeout: cmp.Or(s.httpTimeouts.ReadHeaderTimeout, 10*time.Second),
		ReadTimeout:       cmp.Or(s.httpTimeouts.ReadTimeout, 30*time.Second),
		WriteTimeout:      cmp.Or(s.httpTimeouts.WriteTimeout, 10*time.Minute),
		IdleTimeout:       cmp.Or(s.httpTimeouts.IdleTimeout, 120*time.Second),
	}

	resolvedHost := network.ResolveHost(s.host)

	// Store the resolved server host and port in config for LocalBaseURL to use
	// This ensures 0.0.0.0 resolves to actual local IP for client connections
	// and the actual listening port is persisted for profile creation
	if resolvedHost != "" {
		if err := s.config.SetServerHost(resolvedHost); err != nil {
			logrus.WithError(err).Warn("Failed to store server host in config")
		}
	}
	// MENTION: we do not save port into config to avoid unpredict result
	//if err := s.config.SetServerPort(port); err != nil {
	//	logrus.WithError(err).Warn("Failed to store server port in config")
	//}

	scheme := "http"

	webUIURL := fmt.Sprintf("%s://%s:%d", scheme, resolvedHost, port)
	if s.config.HasUserToken() {
		webUIURL = fmt.Sprintf("%s/login/%s", webUIURL, s.config.GetUserToken())
	}

	if s.openBrowser && s.enableUI {
		fmt.Printf("Starting server and opening browser...\n")
	} else {
		fmt.Printf("Starting server...\n")
	}

	// Use a channel to capture the immediate error if ListenAndServe fails
	serverError := make(chan error, 1)
	go func() {
		serverError <- s.httpServer.ListenAndServe()
	}()

	// Instead of a fixed 100ms sleep, we poll the port. The wait also watches
	// ListenAndServe's error channel so a bind failure (port taken, bad host)
	// returns immediately instead of after the poll ceiling.
	if err := waitForPortOrError(addr, serverError, 2*time.Second); err != nil {
		return err
	}

	// Server is up: only now tell the user where it is. Printing the URL (or
	// the endpoints and key) before the listener exists handed out links that
	// could not be opened yet.
	if !s.enableUI {
		fmt.Printf("OpenAI v1 Chat API endpoint: %s://%s:%d/openai/v1/chat/completions\n", scheme, resolvedHost, port)
		fmt.Printf("Anthropic v1 Message API endpoint: %s://%s:%d/anthropic/v1/messages\n", scheme, resolvedHost, port)
		fmt.Printf("Embeddings API endpoint: %s://%s:%d/tingly/embed/v1/embeddings\n", scheme, resolvedHost, port)
		fmt.Printf("Decisions API endpoint: %s://%s:%d/tingly/decisions/v1/decisions\n", scheme, resolvedHost, port)
		fmt.Printf("Image Generation API endpoint: %s://%s:%d/tingly/imagegen/v1/images/generations\n", scheme, resolvedHost, port)
		fmt.Printf("Image Edit API endpoint: %s://%s:%d/tingly/imagegen/v1/images/edits\n", scheme, resolvedHost, port)
		fmt.Printf("Image Generation (Responses API): %s://%s:%d/tingly/imagegen/v1/responses\n", scheme, resolvedHost, port)
		fmt.Printf("Virtual Model API (OpenAI): %s://%s:%d/virtual/openai/v1/chat/completions\n", scheme, resolvedHost, port)
		fmt.Printf("Virtual Model API (Anthropic): %s://%s:%d/virtual/anthropic/v1/messages\n", scheme, resolvedHost, port)
		fmt.Printf("Mode name: %s\n", constant.DefaultModeName)
		fmt.Printf("Model API key: %s\n", s.config.GetModelToken())
	} else {
		fmt.Printf("Web UI: %s\n", webUIURL)
		if s.openBrowser {
			browser.OpenURL(webUIURL)
		}
	}

	// Block until server shuts down or errors out
	return <-serverError
}

// Helper: Polls the port to ensure it's open before browser opens, and returns
// the ListenAndServe error as soon as it arrives so a bind failure is reported
// at once rather than after the poll ceiling.
func waitForPortOrError(addr string, serverError <-chan error, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		lastErr = err
		select {
		case e := <-serverError:
			return e
		default:
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("timeout: server did not start on %s: %v", addr, lastErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// GetRouter returns the Gin engine for testing purposes
func (s *Server) GetRouter() *gin.Engine {
	return s.engine
}

// GetLoadBalancer returns the load balancer instance
func (s *Server) GetLoadBalancer() *protocolserver.LoadBalancer {
	return s.loadBalancer
}

// CloseVirtualModelServer stops the private virtual-model HTTP server started
// by NewServer. Stop calls it; test harnesses that build a Server without
// Start must call it themselves so the serving goroutine does not outlive the
// test. Safe to call more than once.
func (s *Server) CloseVirtualModelServer() {
	if s.vmodelServer == nil {
		return
	}
	if err := s.vmodelServer.Close(); err != nil {
		logrus.WithError(err).Debug("vmodel server shutdown")
	}
	s.vmodelServer = nil
}

// GetVirtualModelService returns the in-process virtual-model service, so
// embedding callers (e.g. the duo harness child) can register additional
// virtual models before Start.
func (s *Server) GetVirtualModelService() *virtualserver.Service {
	return s.virtualModelService
}

// HealthMonitor returns the server's health monitor
func (s *Server) HealthMonitor() *loadbalance.HealthMonitor {
	return s.healthMonitor
}

// StartRemoteCoder starts the remote control service if not already running
func (s *Server) StartRemoteCoder() error {
	s.remoteCoderMu.Lock()
	defer s.remoteCoderMu.Unlock()

	// Already running
	if s.remoteCoderCancel != nil {
		logrus.Debug("Remote control already running")
		return nil
	}

	// Check if imbotsettings handler is available
	if s.imbotSettingsHandler == nil {
		return fmt.Errorf("imbotsettings handler not available")
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.remoteCoderCtx = ctx
	s.remoteCoderCancel = cancel

	logrus.Info("Starting remote control service...")

	// Start all enabled bots through the imbotsettings handler
	go func() {
		if err := s.imbotSettingsHandler.StartAllEnabled(ctx); err != nil && ctx.Err() == nil {
			logrus.WithError(err).Warn("Failed to start some enabled bots")
		}
		// Keep context alive until canceled
		<-ctx.Done()
		logrus.Info("Remote control service stopped")
	}()

	return nil
}

// StopRemoteCoder stops the remote control service if running
func (s *Server) StopRemoteCoder() {
	s.remoteCoderMu.Lock()
	defer s.remoteCoderMu.Unlock()

	if s.remoteCoderCancel == nil {
		logrus.Debug("Remote control not running")
		return
	}

	// Cancel the context first
	s.remoteCoderCancel()
	s.remoteCoderCancel = nil
	s.remoteCoderCtx = nil

	// Stop all bots through the imbotsettings handler
	if s.imbotSettingsHandler != nil {
		s.imbotSettingsHandler.StopAll()
		logrus.Info("All bots stopped via imbotsettings handler")
	}

	logrus.Info("Remote-coder stopped")
}

// IsRemoteCoderRunning returns whether the remote control service is running
func (s *Server) IsRemoteCoderRunning() bool {
	s.remoteCoderMu.Lock()
	defer s.remoteCoderMu.Unlock()
	return s.remoteCoderCancel != nil
}

// SyncRemoteCoderBots syncs bots with the remote control bot manager
func (s *Server) SyncRemoteCoderBots(ctx context.Context) error {
	if s.imbotSettingsHandler == nil {
		return fmt.Errorf("bot manager not available")
	}
	return s.imbotSettingsHandler.Sync(ctx)
}

// Stop gracefully stops the HTTP server
func (s *Server) Stop(ctx context.Context) error {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.ctx = nil
	}

	if s.httpServer == nil {
		return nil
	}

	// Stop remote control if running
	s.StopRemoteCoder()

	// Shutdown ImBot settings handler
	if s.imbotSettingsHandler != nil {
		s.imbotSettingsHandler.Shutdown()
		log.Println("ImBot settings handler stopped")
	}

	if s.projects != nil {
		if err := s.projects.Close(); err != nil {
			log.Printf("Projects close: %v", err)
		} else {
			log.Println("Projects threads stopped")
		}
	}

	if s.remoteHosts != nil {
		s.remoteHosts.Close()
		s.remoteHosts = nil
		log.Println("Remote host connections stopped")
	}

	if s.localInference != nil {
		if err := s.localInference.Close(); err != nil {
			log.Printf("Local inference close: %v", err)
		} else {
			log.Println("Local inference stopped")
		}
		s.localInference = nil
	}

	// Stop token refresher
	if s.oauthRefresher != nil {
		s.oauthRefresher.Stop()
		log.Println("OAuth token auto-refresh stopped")
	}

	// Stop provider quota auto-refresh
	if s.quotaManager != nil {
		s.quotaManager.StopAutoRefresh()
		log.Println("Provider quota auto-refresh stopped")
	}

	if s.quotaWindowStop != nil {
		s.quotaWindowStop()
		s.quotaWindowStop = nil
	}

	if err := s.undoCodexImportOnStop(); err != nil {
		logrus.WithError(err).Warn("Failed to auto-undo Codex import on stop")
	}

	// Stop configuration watcher
	if s.watcher != nil {
		s.watcher.Stop()
		log.Println("Configuration watcher stopped")
	}

	// Close all MCP sessions and terminate subprocesses
	if s.mcpRuntime != nil {
		s.mcpRuntime.Close()
		log.Println("MCP runtime stopped: all sessions closed and subprocesses terminated")
	}

	s.CloseRecordSinks()

	// Shutdown OTel meter setup
	if s.otelSetup != nil {
		if err := s.otelSetup.Shutdown(ctx); err != nil {
			logrus.Errorf("OTel shutdown error: %v", err)
		}
	}

	// Close all database stores via StoreManager
	if s.config.StoreManager() != nil {
		if err := s.config.StoreManager().Close(); err != nil {
			logrus.Errorf("Error closing stores: %v", err)
		}
	}

	s.CloseVirtualModelServer()

	fmt.Println("Shutting down server...")
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) undoCodexImportOnStop() error {
	if s == nil || s.config == nil {
		return nil
	}
	if !s.config.GetScenarioExtensionBool(typ.ScenarioCodex, codeximport.ImportStateAutoUndoOnStopKey()) {
		return nil
	}
	if !s.config.GetScenarioExtensionBool(typ.ScenarioCodex, codeximport.ImportStateActiveKey()) {
		return nil
	}

	targetProvider := s.config.GetScenarioExtensionString(typ.ScenarioCodex, codeximport.ImportStateSourceProviderKey())
	sourceProvider := s.config.GetScenarioExtensionString(typ.ScenarioCodex, codeximport.ImportStateTargetProviderKey())
	if sourceProvider == "" || targetProvider == "" {
		return nil
	}

	importer := codeximport.NewImporter()
	_, err := importer.ImportOpenAISessions(codeximport.ImportOpenAISessionsRequest{
		SourceProvider: sourceProvider,
		TargetProvider: targetProvider,
		CodexHome:      s.config.GetScenarioExtensionString(typ.ScenarioCodex, codeximport.ImportStateCodexHomeKey()),
		SqliteHome:     s.config.GetScenarioExtensionString(typ.ScenarioCodex, codeximport.ImportStateSqliteHomeKey()),
		StateDBPath:    s.config.GetScenarioExtensionString(typ.ScenarioCodex, codeximport.ImportStateStateDBPathKey()),
		DryRun:         false,
	})
	if err != nil {
		return err
	}
	return s.config.SetScenarioExtensions(typ.ScenarioCodex, map[string]interface{}{
		codeximport.ImportStateActiveKey():         false,
		codeximport.ImportStateSourceProviderKey(): nil,
		codeximport.ImportStateTargetProviderKey(): nil,
		codeximport.ImportStateCodexHomeKey():      nil,
		codeximport.ImportStateSqliteHomeKey():     nil,
		codeximport.ImportStateStateDBPathKey():    nil,
		codeximport.ImportStateAutoUndoOnStopKey(): false,
	})
}

// CloseRecordSinks flushes and closes every scenario recording sink. Stop
// calls it; an embedder that never called Start (e.g. a test harness serving
// the router through httptest) calls it before removing the record dir, so
// no sink writes into the dir after it is gone. A later request opens a new
// sink.
func (s *Server) CloseRecordSinks() {
	s.scenarioRecordSinksMu.Lock()
	defer s.scenarioRecordSinksMu.Unlock()
	for scenario, sink := range s.scenarioRecordSinks {
		if sink != nil {
			sink.Close()
			logrus.Debugf("Closed scenario recording sink for %s", scenario)
		}
	}
	s.scenarioRecordSinks = make(map[typ.RuleScenario]*obs.Sink)
}

// CloseMCPRuntime releases external sessions and subprocesses for embedded servers.
func (s *Server) CloseMCPRuntime() {
	if s.mcpRuntime != nil {
		s.mcpRuntime.Close()
	}
}
