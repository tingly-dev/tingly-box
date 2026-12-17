package server

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertool"
	"github.com/tingly-dev/tingly-box/internal/recording"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ServerOption defines a functional option for Server configuration
type ServerOption func(*Server)

// WithDefault applies all default server options
func WithDefault() ServerOption {
	return func(s *Server) {
		s.enableUI = true    // Default: UI enabled
		s.openBrowser = true // Default: open browser enabled
		s.host = ""          // Default: empty host (resolves to localhost)
	}
}

func WithVersion(version string) ServerOption {
	return func(s *Server) {
		s.version = version
	}
}

// WithLaunchSource records how this process was itself invoked ("", "binary",
// "npx", "npm" — see internal/shortcut's Source* constants), so the
// /api/v1/shortcut handler can build a shortcut that relaunches the same way,
// without any detection or persistence (mirrors the CLI's own --source flag).
func WithLaunchSource(source string) ServerOption {
	return func(s *Server) {
		s.launchSource = source
	}
}

// WithInstanceToken sets the token the health endpoint echoes in the
// X-Tingly-Instance header. A launcher generates a fresh token per start,
// hands it to this server, and then requires it back — so a restart cannot be
// fooled by an older instance that is still answering on the same port. An
// empty token (the default) makes the header absent.
func WithInstanceToken(token string) ServerOption {
	return func(s *Server) {
		s.instanceToken = token
	}
}

// WithUI enables or disables the UI for the server
func WithUI(enabled bool) ServerOption {
	return func(s *Server) {
		s.enableUI = enabled
	}
}

func WithHost(host string) ServerOption {
	return func(s *Server) {
		s.host = host
	}
}

// WithOpenBrowser enables or disables automatic browser opening
func WithOpenBrowser(enabled bool) ServerOption {
	return func(s *Server) {
		s.openBrowser = enabled
	}
}

// WithRecordDir sets the scenario-level record directory
func WithRecordDir(dir string) ServerOption {
	return func(s *Server) {
		s.recordDir = dir
	}
}

// WithProjectsDir sets the directory embedded Projects keeps its database and
// thread worktrees in.
func WithProjectsDir(dir string) ServerOption {
	return func(s *Server) {
		s.projectsDir = dir
	}
}

// WithDesignAgents runs the Design editor's agent on svc instead of the
// Claude Code CLI (tests pass agentboot/engine/enginetest's scripted agent).
func WithDesignAgents(svc *agentboot.AgentService) ServerOption {
	return func(s *Server) {
		s.designAgents = svc
	}
}

// WithRecordingCAS toggles content-addressed dedup alongside the default
// gzip recording. When enabled, each session is written twice: once as a
// gzip JSONL.gz (default), and once as content-addressed slim JSONL plus a
// per-record blob tree. Useful for cross-session prompt analysis and replay.
func WithRecordingCAS(enabled bool) ServerOption {
	return func(s *Server) {
		s.recordCAS = enabled
	}
}

// WithGuardrails sets a guardrails runtime for stream evaluation.
func WithGuardrails(runtime *guardrails.Guardrails) ServerOption {
	return func(s *Server) {
		s.guardrailsState.SetRef(runtime)
	}
}

// WithServertoolProviders registers additional in-process server tools. They
// join the servertool pipeline alongside the configured advisor and survive
// config hot reload. Used by the protocol harness to exercise server-owned
// tool loops without an external MCP source.
func WithServertoolProviders(providers ...servertool.ToolProvider) ServerOption {
	return func(s *Server) {
		s.servertoolProviders = append(s.servertoolProviders, providers...)
	}
}

// WithDebug enables or disables debug mode for the server
func WithDebug(enabled bool) ServerOption {
	return func(s *Server) {
		s.debug = enabled
	}
}

// HTTPTimeouts overrides the timeouts Start() arms on the underlying
// http.Server. Zero fields keep Start()'s hardcoded default for that field —
// see WithHTTPTimeouts.
type HTTPTimeouts struct {
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

// WithHTTPTimeouts overrides the http.Server timeouts Start() otherwise
// hardcodes (ReadHeaderTimeout: 10s, ReadTimeout: 30s, WriteTimeout: 10m,
// IdleTimeout: 120s). Only non-zero fields in HTTPTimeouts are applied; the
// rest keep Start()'s defaults. Production callers have no reason to use
// this — it exists so tests can arm a real http.Server with a short
// WriteTimeout/ReadTimeout to exercise deadline-dependent behavior (e.g.
// ClearServerIOTimeouts, see internal/middleware/io_timeout_test.go)
// without hand-rolling a parallel http.Server outside the real Start() path.
func WithHTTPTimeouts(t HTTPTimeouts) ServerOption {
	return func(s *Server) {
		s.httpTimeouts = t
	}
}

// WithMultiLogger sets the multi-mode logger for the server
func WithMultiLogger(logger *obs.MultiLogger) ServerOption {
	return func(s *Server) {
		s.multiLogger = logger
	}
}

// WithTemplateManager allows TBE to inject a custom TemplateManager.
// This follows the same pattern as WithAuthMiddleware for consistency.
func WithTemplateManager(tm *catalog.ProviderCatalogManager) ServerOption {
	return func(s *Server) {
		s.templateManager = tm
		if s.config != nil {
			s.config.SetTemplateManager(tm)
		}
	}
}

// WithAuthMiddleware sets custom auth middlewares for WebUI and Model API endpoints
// This allows TBE to inject its own JWT auth middleware instead of using
// tingly-box's default UserAuthMiddleware and ModelAuthMiddleware
//
// Usage in TBE:
//
//	server := NewServer(cfg,
//	    WithAuthMiddleware(tbeUserAuth, tbeModelAuth),
//	)
func WithAuthMiddleware(userAuth, modelAuth gin.HandlerFunc) ServerOption {
	return func(s *Server) {
		s.customUserAuthMiddleware = userAuth
		s.customModelAuthMiddleware = modelAuth
	}
}

// WithUserAuthMiddleware sets a custom user auth middleware for WebUI endpoints
// Use this if you only want to replace UserAuthMiddleware but keep ModelAuthMiddleware
func WithUserAuthMiddleware(userAuth gin.HandlerFunc) ServerOption {
	return func(s *Server) {
		s.customUserAuthMiddleware = userAuth
	}
}

// WithModelAuthMiddleware sets a custom model auth middleware for Model API endpoints
// Use this if you only want to replace ModelAuthMiddleware but keep UserAuthMiddleware
func WithModelAuthMiddleware(modelAuth gin.HandlerFunc) ServerOption {
	return func(s *Server) {
		s.customModelAuthMiddleware = modelAuth
	}
}

// sinkOpts derives obs.SinkOption values from the server's recording config.
func (s *Server) sinkOpts() []obs.SinkOption {
	var opts []obs.SinkOption
	if s.recordCAS {
		opts = append(opts, obs.WithCASExporter())
	}
	return opts
}

// GetOrCreateScenarioSink gets or creates a recording sink for the specified
// scenario. The sink is created on-demand and cached for subsequent use.
// mode is the request's effective recording selection (rule override or
// scenario default, already resolved by the caller) — passing it in lets a
// rule-level recording flag create the sink even when the scenario-level
// flag is off. Per-request capture-point filtering happens in the recorder,
// not here; the sink just needs to exist.
func (s *Server) GetOrCreateScenarioSink(scenario typ.RuleScenario, mode obs.RecordMode) *obs.Sink {
	s.scenarioRecordSinksMu.Lock()
	defer s.scenarioRecordSinksMu.Unlock()

	// Return existing sink if already created
	if sink, exists := s.scenarioRecordSinks[scenario]; exists {
		return sink
	}

	if !typ.RecordingMode(mode).Enabled() {
		return nil
	}

	sink := obs.NewSink(s.recordDir, mode, s.sinkOpts()...)
	if sink == nil {
		// Sink creation failed or recording is disabled (empty recordDir)
		// This is expected when no record directory is configured
		logrus.Debugf("Failed to create scenario recording sink for %s", scenario)
		return nil
	}

	s.scenarioRecordSinks[scenario] = sink
	logrus.Debugf("Created scenario recording sink for %s, mode: %s, directory: %s", scenario, mode, s.recordDir)
	return sink
}

// EnsureProtocolRecorder delegates to the AI Model API handler, which owns
// the ProtocolRecorder type. Kept as a thin root wrapper since callers
// (anthropic_message.go and its tests) have not moved to aimodel yet.
func (s *Server) EnsureProtocolRecorder(c *gin.Context, scenario string, provider *typ.Provider, model string, mode obs.RecordMode, bs []byte) *recording.ProtocolRecorder {
	return s.aiHandler.EnsureProtocolRecorder(c, scenario, provider, model, mode, bs)
}
