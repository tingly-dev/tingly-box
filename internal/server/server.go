package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/internal/otel"
	"github.com/tingly-dev/tingly-box/internal/otel/tracker"
	"github.com/tingly-dev/tingly-box/internal/protocolserver"
	"github.com/tingly-dev/tingly-box/internal/routing"
	"github.com/tingly-dev/tingly-box/internal/vision/visionproxy"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/ai/oauth"
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/ai/quota/fetcher"
	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/localinfer"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/middleware"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/probe"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertool"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/hooks"
	guardrailsmodule "github.com/tingly-dev/tingly-box/internal/server/module/guardrails"
	imbotmodule "github.com/tingly-dev/tingly-box/internal/server/module/imbot"
	oauthmodule "github.com/tingly-dev/tingly-box/internal/server/module/oauth"
	providerQuotaModule "github.com/tingly-dev/tingly-box/internal/server/module/providerquota"
	scenariomodule "github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/worker/tokenrefresh"
	"github.com/tingly-dev/tingly-box/pkg/auth"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/remote/channel"
	"github.com/tingly-dev/tingly-box/remote/interaction"
	"github.com/tingly-dev/tingly-box/remote/scenario"
	vmodelclient "github.com/tingly-dev/tingly-box/vmodel/client"
	"github.com/tingly-dev/tingly-box/vmodel/virtualserver"
)

// Server represents the HTTP server
type Server struct {
	config     *config.Config
	jwtManager *auth.JWTManager
	engine     *gin.Engine
	httpServer *http.Server
	watcher    *config.Watcher

	// schema is true only for the route-description server GenerateOpenAPI
	// builds: route registration must then skip anything that touches disk
	// or starts work (see engineModules / apiModules).
	schema bool

	// multi-mode logger for text + JSON + memory output
	multiLogger *obs.MultiLogger

	// middleware
	authMW          *middleware.AuthMiddleware
	memoryLogMW     *middleware.MemoryLog
	loadBalancer    *protocolserver.LoadBalancer
	loadBalancerAPI *LoadBalancerAPI
	healthMonitor   *loadbalance.HealthMonitor

	// client pool for caching
	clientPool *client.ClientPool

	// localInference is the in-process tingly-infer manager for local
	// providers (.design/local-inference.md). Nil unless configured.
	localInference *localinfer.Manager

	// OAuth manager
	oauthManager *oauth.Manager

	// OAuth handler (module)
	oauthHandler *oauthmodule.Handler

	// ImBot lifecycle controller (module). Concrete impl is *imbot.Handler;
	// using the interface keeps the seam narrow and replaces the previous
	// untyped interface{} that required inline type assertions everywhere.
	imbotSettingsHandler imbotmodule.LifecycleController

	// remoteHosts owns the SSH connections to other tingly-box instances
	// (.design/remote-hosts.md). Nil when the feature's config dir is unknown
	// or its secrets file is unusable.
	remoteHosts *remotehost.Manager

	// remote middle-layer state. The channel registry holds running
	// imbot Channel adapters; the interaction registry stores pending
	// long-poll results; the scenario registry routes /tingly/:scenario
	// events to plugins (claudecode is the first one). All three are
	// lazily constructed in UseUIEndpoints; the notify HTTP module
	// falls back to desktop notifications when they're absent.
	channelRegistry     *channel.Registry
	interactionRegistry *interaction.Registry[interaction.Result]
	scenarioRegistry    *scenario.Registry

	// OAuth refresher for OAuth auto-refresh
	oauthRefresher *tokenrefresh.OAuthRefresher

	// OAuth callback server (for providers requiring specific ports like Codex on 1455)
	oauthCallbackServer *http.Server

	// Dynamic callback servers (one per active OAuth flow)
	callbackServers   map[string]*oauth.CallbackServer
	callbackServersMu sync.RWMutex

	// template manager for provider templates
	templateManager *catalog.ProviderCatalogManager

	// probeE2e runs SDK-level end-to-end probes for the /api/v2/probe endpoint.
	probeE2e *probe.E2EProber

	// probeLight powers /api/v2/probe/lightweight — optional key validation.
	probeLight *probe.LightProber

	// mcp runtime for external MCP tools
	mcpRuntime *mcpruntime.Runtime

	// servertool pipeline — owns virtual tool providers and hook list
	servertoolPipeline *servertool.Pipeline
	// servertoolProviders are extra in-process server tools supplied through
	// WithServertoolProviders; registerServertoolPipeline registers them at
	// startup.
	servertoolProviders []servertool.ToolProvider

	// guardrails runtime state (owned by protocolserver; constructed in
	// NewServer before anything reads it)
	guardrailsState    *protocolserver.GuardrailsState
	guardrailsConfigMu sync.Mutex

	// scenario-specific recording sinks (created on-demand when recording flag is enabled)
	scenarioRecordSinks   map[typ.RuleScenario]*obs.Sink
	scenarioRecordSinksMu sync.RWMutex

	// affinity store for smart routing session-model locking
	affinityStore *protocolserver.AffinityStore

	// routing selector for service selection pipeline
	routingSelector *routing.SimpleSelector

	// vision proxy service, reused by the scenario-level vision proxy plugin
	// (also registered into the smart-routing registry for the proxy_vision op)
	visionProxyService *visionproxy.Service

	// OTel meter setup for unified token tracking
	otelSetup    *otel.Setup
	tokenTracker *tracker.TokenTracker

	// virtual model service (registries + gin handlers) and the private HTTP
	// server vmodel providers are dispatched to
	virtualModelService *virtualserver.Service
	vmodelServer        *virtualserver.Server

	// quota manager for provider quota tracking
	quotaManager providerQuotaModule.Manager

	// scenario serves the scenario routes and, through the same tier
	// listing and route resolution, Projects' profile API (scenarioHandler).
	scenarioOnce sync.Once
	scenarioH    *scenariomodule.Handler

	// stops the hourly quota-window request loop
	quotaWindowStop context.CancelFunc

	// projects is nil when it could not open its store; Stop closes it so
	// no thread's Claude Code process outlives the server.
	projects *projectsapp.App
	// designAgents runs the Design editor's agent; nil uses the Claude Code CLI.
	designAgents *agentboot.AgentService

	// options
	enableUI    bool
	openBrowser bool
	host        string
	debug       bool
	// listenPort is the port Start listens on; 0 before Start.
	listenPort int

	// httpTimeouts overrides the http.Server ReadHeaderTimeout/ReadTimeout/
	// WriteTimeout/IdleTimeout values Start() otherwise hardcodes. Zero
	// fields fall back to those defaults — see WithHTTPTimeouts.
	httpTimeouts HTTPTimeouts

	// record options (recording enablement is flag-driven per scenario —
	// see GetScenarioRecordMode; these only configure where/how sinks write)
	recordDir string
	// projectsDir is where embedded Projects keeps its data; empty falls back
	// to "<config dir>-project".
	projectsDir string
	recordCAS   bool // additionally write content-addressed slim records + blobs

	// remote control lifecycle management
	remoteCoderCtx    context.Context
	remoteCoderCancel context.CancelFunc
	remoteCoderMu     sync.Mutex

	// account concurrency/usage limits (nil-safe); see .design/routing-limits.md
	limitsGuard   *routing.LimitsGuard
	limitPolicies *db.LimitPolicyStore // person / team / model policies (nil = scopes off)

	// lifecycle management for long-lived background components created during setup
	ctx    context.Context
	cancel context.CancelFunc

	// custom auth middleware (optional, for TBE integration)
	customUserAuthMiddleware  gin.HandlerFunc // For Web UI routes
	customModelAuthMiddleware gin.HandlerFunc // For Model API routes

	version string

	// launchSource is how this process was itself invoked ("", "binary", "npx", "npm") — see WithLaunchSource.
	launchSource string

	// instanceToken is echoed on the health endpoint so a launcher can prove
	// the response came from the server it just started (see
	// WithInstanceToken and internal/command/readiness).
	instanceToken string

	// webHandler serves the status, log, request-trace and token endpoints
	// (log_handler.go, model_request_handler.go, status_handler.go,
	// token_handler.go). Constructed as the LAST step of
	// NewServer, after every field it depends on (memoryLogMW, multiLogger,
	// config, jwtManager, ...) has already been set — do not move this
	// construction earlier without checking every field it reads.
	webHandler *WebHandler

	// guardrailsHandler is the WebUI Management API's guardrails admin
	// handler (internal/server/module/guardrails.Handler). Same construction
	// constraint as webHandler above.
	guardrailsHandler *guardrailsmodule.Handler

	// aiHandler is the AI Model API's aggregate handler
	// (internal/protocolserver.ProtocolHandler), covering protocol dispatch,
	// transform, passthrough, failover, MCP-in-gateway and recording.
	// Same last-step construction constraint as webHandler above — every
	// field/callback in protocolserver.ProtocolHandlerDeps must already be set.
	aiHandler *protocolserver.ProtocolHandler
}

// NewServer creates a new HTTP server instance with functional options
func NewServer(cfg *config.Config, opts ...ServerOption) *Server {
	ctx, cancel := context.WithCancel(context.Background())

	// Start with default options
	allOpts := append([]ServerOption{WithDefault()}, opts...)

	// Default options
	server := &Server{
		config:          cfg,
		ctx:             ctx,
		cancel:          cancel,
		guardrailsState: protocolserver.NewGuardrailsState(cfg),
	}

	// Apply all options (defaults + provided)
	for _, opt := range allOpts {
		opt(server)
	}
	// Config apply points local clients at the listen address (LocalBaseURL).
	cfg.SetServerListenHost(server.host)

	// Set gin mode based on debug flag
	if server.debug {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}

	// Check and generate tokens if needed
	jwtManager := auth.NewJWTManager(cfg.GetJWTSecret())

	if !cfg.HasUserToken() {
		log.Println("No user token found in global config, generating new user token...")
		apiKey, err := jwtManager.GenerateAPIKey("user")
		if err != nil {
			logrus.Debugf("Failed to generate user API key: %v", err)
		} else {
			if err := cfg.SetUserToken(apiKey); err != nil {
				logrus.Debugf("Failed to save generated user token: %v", err)
			} else {
				logrus.Debugf("Generated and saved new user API token: %s", apiKey)
			}
		}
	} else {
		logrus.Debugf("Using existing user token from global config")
	}

	if !cfg.HasModelToken() {
		log.Println("No model token found in global config, generating new model token...")
		apiKey, err := jwtManager.GenerateAPIKey("model")
		if err != nil {
			logrus.Debugf("Failed to generate model API key: %v", err)
		} else {
			apiKey = "tingly-box-" + apiKey
			if err := cfg.SetModelToken(apiKey); err != nil {
				logrus.Debugf("Failed to save generated model token: %v", err)
			} else {
				logrus.Debugf("Generated and saved new model API token: %s", apiKey)
			}
		}
	} else {
		logrus.Debugf("Using existing model token from global config")
	}

	// Create server struct first with applied options
	server.jwtManager = jwtManager
	server.engine = gin.New()
	server.clientPool = client.NewClientPool()
	if cfg.LocalInference.Enabled() {
		if local, err := localinfer.New(cfg.LocalInference); err != nil {
			logrus.WithError(err).Error("Local inference is configured but failed to initialize")
			server.clientPool.SetLocalInference(nil, err)
		} else {
			server.localInference = local
			server.clientPool.SetLocalInference(local, nil)
			logrus.Infof("Local inference ready with %d model(s)", len(local.IDs()))
		}
	}
	server.scenarioRecordSinks = make(map[typ.RuleScenario]*obs.Sink)
	historyStore := guardrailsutils.NewStore(200, config.HistoryPath(cfg.ConfigDir))
	grRuntime := server.guardrailsState.Current()
	if grRuntime == nil {
		server.guardrailsState.SetRef(&guardrails.Guardrails{History: historyStore})
	} else if grRuntime.HistoryStore() == nil {
		grRuntime.SetHistoryStore(historyStore)
	}

	// Auto-load guardrails if enabled and not injected explicitly.
	server.initGuardrailsRuntime()

	// Initialize multi-mode memory log middleware for HTTP request logging
	// Logs are written to both multi-mode logger (persistence) and memory (quick access)
	memoryLogMW := middleware.NewMemoryLogMiddleware(server.multiLogger)

	// Initialize API token manager (for multi-tenant authentication)
	var apiTokenManager *auth.APITokenManager
	if cfg.IsMultiTenantEnabled() {
		apiTokenMgr, err := auth.NewAPITokenManager(auth.APITokenManagerConfig{
			SecretKey:     cfg.GetAPITokenSecret(),
			SigningMethod: cfg.GetAPITokenAlgorithm(),
			Issuer:        cfg.GetAPITokenIssuer(),
		})
		if err != nil {
			logrus.Warnf("Failed to create API token manager: %v", err)
		} else {
			apiTokenManager = apiTokenMgr
		}
	}

	// Initialize auth middleware
	authMW := middleware.NewAuthMiddleware(cfg, jwtManager, apiTokenManager, nil) // apiTokenStore will be set later

	// Initialize health monitor
	healthMonitor := loadbalance.NewHealthMonitor(cfg.HealthMonitor)

	// Initialize health filter
	healthFilter := routing.NewHealthFilter(healthMonitor)

	// Initialize template manager first (needed for capacity config)
	var templateURL string
	if cfg.ProviderTemplateSource != "" {
		templateURL = cfg.ProviderTemplateSource
	} else {
		templateURL = catalog.CatalogGitHubURL
	}
	templateManager := catalog.NewProviderCatalogManager(catalog.WithGitHubURL(templateURL))
	if err := templateManager.Initialize(context.Background()); err != nil {
		logrus.Debugf("Failed to fetch from GitHub, using embedded provider templates: %v", err)
	} else {
		logrus.Debugf("Provider templates initialized (version: %s)", templateManager.GetVersion())
	}

	// Initialize load balancer
	loadBalancer := protocolserver.NewLoadBalancer(cfg, healthFilter)

	// Initialize affinity store for smart routing
	affinityStore := protocolserver.NewAffinityStore(0) // 0 = use default TTL

	// Initialize routing selector with pipeline. Pass multiLogger so smart
	// routing stages emit per-request evaluation traces to the smart_routing
	// log source viewable from the frontend system log page.
	serviceSelector := routing.NewServiceSelectorWithLogger(cfg, affinityStore, loadBalancer, server.multiLogger)
	simpleSelector := routing.NewSimpleSelector(serviceSelector)
	limitsGuard := initLimits(ctx, cfg, serviceSelector)
	server.limitsGuard = limitsGuard

	// Initialize load balancer API
	loadBalancerAPI := NewLoadBalancerAPI(loadBalancer, cfg)

	// Initialize OAuth module dependencies.
	// Per-flow callback base URLs are passed as request options for providers with port constraints.
	oauthConfig := oauth.NewConfig(
		oauth.WithConfigBaseURL(fmt.Sprintf("http://localhost:%d", cfg.GetServerPort())),
	)
	oauthManager := oauth.NewManager(
		oauth.WithConfig(oauthConfig),
		oauth.WithRegistry(oauth.DefaultRegistry()),
	)
	tokenRefresher := tokenrefresh.NewTokenRefresher(
		tokenrefresh.WithTokenManager(oauthManager),
		tokenrefresh.WithProviderConfig(cfg),
	)

	// Register provider lifecycle hooks for automatic cache invalidation
	poolHook := hooks.NewClientPoolInvalidationHook(server.clientPool)
	cfg.RegisterProviderUpdateHook(poolHook)
	cfg.RegisterProviderDeleteHook(poolHook)
	logrus.Debug("Registered client pool invalidation hook for provider updates")

	// Update server with dependencies
	server.authMW = authMW
	server.memoryLogMW = memoryLogMW
	server.loadBalancer = loadBalancer
	server.loadBalancerAPI = loadBalancerAPI
	server.healthMonitor = healthMonitor
	server.oauthManager = oauthManager
	server.oauthRefresher = tokenRefresher
	server.affinityStore = affinityStore
	server.routingSelector = simpleSelector

	// Wire the vision proxy service. Idempotent — safe across config reloads.
	server.visionProxyService = visionproxy.NewServiceFromPool(server.clientPool, server.config)

	// Start affinity store background GC
	affinityStore.StartGC()

	// Initialize OAuth handler
	server.oauthHandler = oauthmodule.NewHandler(oauthManager, cfg)
	// Set callback server manager (the server itself implements this interface)
	server.oauthHandler.SetCallbackServerManager(server)

	server.templateManager = templateManager

	// Set template manager in config for model fetching fallback
	server.config.SetTemplateManager(templateManager)

	// Auto-register built-in tools (e.g., webtools) if not already present.
	// This must precede NewRuntime: on a first-run config it seeds the MCP
	// runtime config, without which NewRuntime returns nil and MCP stays off
	// until the next restart.
	if err := mcpruntime.RegisterBuiltinTools(cfg.GetMCPRuntimeConfig, cfg.SetToolConfig); err != nil {
		logrus.WithError(err).Warn("mcp: failed to register builtin tools")
	}
	server.mcpRuntime = mcpruntime.NewRuntime(cfg.GetMCPRuntimeConfig)
	server.mcpRuntime.SetClientPool(server.clientPool)
	server.registerImageMCP()
	server.registerAdvisorMCP()

	server.registerServertoolPipeline()

	// E2E probe service handles /api/v2/probe end-to-end without touching *Server.
	server.probeE2e = probe.NewE2EProber(cfg, server.clientPool)
	server.probeLight = probe.NewLightProber(server.clientPool)

	// Initialize OTel for token metrics and tracing. Telemetry is export-only
	// (optional OTLP); persistent usage records are written directly by the
	// usage-tracking layer, so no store references are needed here.
	otelCfg := otel.DefaultConfig()
	otelCfg.ServiceVersion = server.version
	otelSetup, err := otel.NewSetup(context.Background(), otelCfg)
	if err != nil {
		logrus.Warnf("Failed to initialize OTel setup: %v", err)
	} else if otelSetup != nil {
		server.otelSetup = otelSetup
		server.tokenTracker = otelSetup.Tracker()
		logrus.Debugf("OTel setup initialized")
	}

	// Initialize API token store for multi-tenant authentication
	if sm := cfg.StoreManager(); sm == nil {
		logrus.Warnf("StoreManager not available, skipping API token store setup")
	} else if apiTokenManager != nil {
		apiTokenStore := sm.APIToken()
		if apiTokenStore != nil {
			// Update auth middleware with API token store
			server.authMW = middleware.NewAuthMiddleware(cfg, jwtManager, apiTokenManager, apiTokenStore)
			logrus.Debugf("API token store initialized for multi-tenant authentication")
		}
	}

	// Initialize virtual model service
	server.virtualModelService = virtualserver.NewService()
	logrus.Debugf("Virtual model service initialized with default models")

	// Serve the virtual models on a private in-memory listener and hand this
	// server's ClientPool the transport that dials it, so vmodel providers
	// travel the same SDK + transport chain as real upstreams
	// (.design/vmodel-transport.md).
	server.vmodelServer = virtualserver.Serve(server.virtualModelService)
	server.clientPool.SetVModelTransport(vmodelclient.NewTransport(server.vmodelServer.DialContext))

	// Seed builtin virtual-model providers (idempotent). These become first-class
	// rows in the provider store so they show up in the standard UI and dispatch
	// pipeline with APIBase vmodel://openai / vmodel://anthropic.
	if store := cfg.GetProviderStore(); store != nil {
		if err := server.virtualModelService.EnsureBuiltinProviders(store); err != nil {
			logrus.WithError(err).Warn("Failed to seed builtin virtual-model providers")
		} else {
			logrus.Debugf("Builtin virtual-model providers seeded")
		}
	}

	// Initialize provider quota manager
	quotaMgr, err := initQuotaManager(cfg)
	if err != nil {
		logrus.WithError(err).Warn("Failed to initialize provider quota manager")
	} else {
		server.quotaManager = quotaMgr
		// Wire quota into smart routing's service_quota op. Done here,
		// after quota manager init, rather than threading it through the
		// selector constructor above — quota init can fail independently and
		// the op is optional (passes through with no provider wired).
		serviceSelector.SetQuotaProvider(quotaMgr)
		wireLimitsQuota(limitsGuard, quotaMgr)
	}
	warmStartLimits(limitsGuard, cfg, server.UsageStore())
	server.limitPolicies = initLimitPolicies(limitsGuard, cfg, server.UsageStore())

	// Construct the WebUI Management API's control handler. This MUST be the
	// last step before setupMiddleware/setupRoutes — every field it reads
	// (memoryLogMW, multiLogger, jwtManager, config) needs to already be set.
	server.webHandler = NewWebHandler(WebDeps{
		MemoryLogMW: server.memoryLogMW,
		MultiLogger: server.multiLogger,
		Config:      server.config,
		JWTManager:  server.jwtManager,
	})

	// Construct the WebUI Management API's guardrails admin handler. Same
	// last-step constraint as webHandler above — Runtime is *Server
	// itself via the exported adapter methods in guardrails_runtime_adapter.go.
	server.guardrailsHandler = guardrailsmodule.NewHandler(guardrailsmodule.Deps{
		Config:             server.config,
		Runtime:            server,
		GuardrailsConfigMu: &server.guardrailsConfigMu,
	})

	// Construct the AI Model API's aggregate handler. Same last-step
	// constraint as webHandler above. The callback fields reach back into
	// root state that has not moved to protocolserver yet (usage tracking, affinity
	// store, recording sinks, guardrails runtime) — see ProtocolHandlerDeps.
	server.aiHandler = protocolserver.NewHandler(protocolserver.ProtocolHandlerDeps{
		Config:                  server.config,
		TokenTracker:            server.tokenTracker,
		Tracer:                  server.otelSetup.Tracer(),
		HealthMonitor:           server.healthMonitor,
		ClientPool:              server.clientPool,
		LoadBalancer:            server.loadBalancer,
		MCPRuntime:              server.mcpRuntime,
		TemplateManager:         server.templateManager,
		RoutingSelector:         server.routingSelector,
		VisionProxyService:      server.visionProxyService,
		GetServertoolPipeline:   func() *servertool.Pipeline { return server.servertoolPipeline },
		AffinityStore:           server.affinityStore,
		GetOrCreateScenarioSink: server.GetOrCreateScenarioSink,
		GuardrailsState:         server.guardrailsState,
		QuotaReader:             server.quotaManager,
		AccountPermissions:      accountPermissions(server.config),
	})

	// Setup middleware
	server.setupMiddleware()

	// Setup routes
	server.setupRoutes(server.ctx)

	// Setup configuration watcher
	server.setupConfigWatcher()

	// Initialize dynamic callback servers map
	server.callbackServers = make(map[string]*oauth.CallbackServer)

	// Set up health monitor probe function. The lightweight probe (OPTIONS +
	// /models) is cheaper than a full chat request and adequate for liveness:
	// reachability + auth validity is what the health monitor cares about, not
	// per-endpoint capability (which is now declared, not probed).
	if server.healthMonitor != nil {
		server.healthMonitor.SetProbeFunc(func(serviceID string) bool {
			// serviceID format: "<providerUUID>:<model>" (from Service.ServiceID())
			parts := strings.Split(serviceID, ":")
			if len(parts) < 1 {
				return false
			}
			providerUUID := parts[0]

			provider, err := cfg.GetProviderByUUID(providerUUID)
			if err != nil || provider == nil {
				return false
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			return server.probeLight.Probe(ctx, provider).Valid
		})
	}

	return server
}

// UsageStore returns the server's usage store instance for internal integrations.
func (s *Server) UsageStore() *db.UsageStore {
	if s == nil || s.config == nil {
		return nil
	}
	sm := s.config.StoreManager()
	if sm == nil {
		return nil
	}
	return sm.Usage()
}

func (s *Server) Context() context.Context {
	return s.ctx
}

func (s *Server) Cancel() context.CancelFunc {
	return s.cancel
}

// registerServertoolPipeline registers the in-process server tools supplied
// through WithServertoolProviders into the runtime's virtual registry.
func (s *Server) registerServertoolPipeline() {
	pipeline := servertool.NewPipeline()
	for _, provider := range s.servertoolProviders {
		if provider != nil {
			pipeline.Register(provider)
		}
	}
	if registry := s.mcpRuntime.VirtualRegistry(); registry != nil {
		pipeline.RegisterInto(registry)
	}
	s.servertoolPipeline = pipeline
}

// setupConfigWatcher initializes the configuration hot-reload watcher
func (s *Server) setupConfigWatcher() {
	watcher, err := config.NewConfigWatcher(s.config)
	if err != nil {
		logrus.Debugf("Failed to create config watcher: %v", err)
		return
	}

	// Add default watch file (main config file)
	if err := watcher.AddWatchFile(s.config.ConfigFile); err != nil {
		logrus.Debugf("Failed to add config file to watcher: %v", err)
		return
	}

	s.watcher = watcher

	// Projects is built in setupRoutes, before this watcher exists; tell it
	// here that a saved config (rules, profiles, the listen address, the
	// token, a hand edit) changes what its resident sessions launch with.
	if !s.schema {
		watcher.AddCallback(func(*config.Config) { s.projectsConfigChanged() })
	}

	// Add callback for configuration changes
	watcher.AddCallback(func(newConfig *config.Config) {
		logrus.Debugln("Configuration updated, reloading...")
		// Update JWT manager with new secret if changed
		s.jwtManager = auth.NewJWTManager(newConfig.JWTSecret)
		logrus.Debugln("JWT manager reloaded with new secret")

		// Re-sync guardrails based on updated config flags.
		s.syncGuardrailsFromConfig()
	})
}

// initQuotaManager initializes the provider quota manager
func initQuotaManager(cfg *config.Config) (*quota.Manager, error) {
	// The quota store is the StoreManager's (db.QuotaStore over the shared
	// connection to tingly.db), rather than a second connection pool against
	// the same file.
	//
	// There is no fallback on purpose: every Server is built from a
	// config.NewConfig, which fails outright if the StoreManager cannot be
	// created, so a missing one means something is wrong rather than
	// something to route around. Opening a private connection here would
	// resolve a relative path against the process CWD — a stray second
	// database, which is the failure this is meant to prevent.
	sm := cfg.StoreManager()
	if sm == nil || sm.Quota() == nil {
		return nil, errors.New("quota manager requires an initialized store manager")
	}
	store := sm.Quota()

	// Create quota manager with default config
	qConfig := quota.DefaultConfig()
	quotaMgr := quota.NewManager(qConfig, store, cfg, logrus.StandardLogger())

	// Register all built-in fetchers
	fetcher.RegisterAll(quotaMgr, logrus.StandardLogger())

	logrus.Info("Provider quota manager initialized")
	return quotaMgr, nil
}

// applyVisionProxy is the single entry point for the vision proxy plugin,
// covering both the rule-level and scenario-level scopes. It must run before
// service selection (after the rule is resolved). Delegates to
// visionproxy.Service — see internal/vision/visionproxy and
// .design/vision-proxy.md for the design.
func (s *Server) applyVisionProxy(c *gin.Context, scenarioType typ.RuleScenario, rule *typ.Rule, typedRequest any) {
	s.visionProxyService.Apply(c.Request.Context(), s.config, scenarioType, rule, typedRequest)
}

// accountPermissions exposes the API token store's permission checks to the
// model handler. nil means every permission is denied, which is what a config
// without a store manager (tests, schema-only runs) should get.
func accountPermissions(cfg *config.Config) protocolserver.AccountPermissionReader {
	if cfg == nil {
		return nil
	}
	sm := cfg.StoreManager()
	if sm == nil {
		return nil
	}
	if store := sm.APIToken(); store != nil {
		return store
	}
	return nil
}
