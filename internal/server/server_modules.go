package server

import (
	"context"
	"path/filepath"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/codeximport"
	"github.com/tingly-dev/tingly-box/internal/server/module/configapply"
	debugmodule "github.com/tingly-dev/tingly-box/internal/server/module/debug"
	"github.com/tingly-dev/tingly-box/internal/server/module/imbot"
	infermodule "github.com/tingly-dev/tingly-box/internal/server/module/infer"
	limitsmodule "github.com/tingly-dev/tingly-box/internal/server/module/limits"
	mcpmodule "github.com/tingly-dev/tingly-box/internal/server/module/mcp"
	notifymodule "github.com/tingly-dev/tingly-box/internal/server/module/notify"
	projectsmodule "github.com/tingly-dev/tingly-box/internal/server/module/projects"
	providerQuotaModule "github.com/tingly-dev/tingly-box/internal/server/module/providerquota"
	remotehostsmodule "github.com/tingly-dev/tingly-box/internal/server/module/remotehosts"
	"github.com/tingly-dev/tingly-box/internal/server/module/sharing"
	"github.com/tingly-dev/tingly-box/internal/server/module/statusline"
	"github.com/tingly-dev/tingly-box/internal/server/module/team"
	"github.com/tingly-dev/tingly-box/internal/server/module/uiprefs"
	usagemodule "github.com/tingly-dev/tingly-box/internal/server/module/usage"
	virtualmodelmodule "github.com/tingly-dev/tingly-box/internal/server/module/virtualmodel"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/channel"
	"github.com/tingly-dev/tingly-box/remote/chat"
	"github.com/tingly-dev/tingly-box/remote/interaction"
	remotescenario "github.com/tingly-dev/tingly-box/remote/scenario"
	"github.com/tingly-dev/tingly-box/remote/scenario/builtin/claudecode"
)

// This file is the single place that decides which HTTP modules the server
// mounts and how each is constructed. The running server and OpenAPI schema
// generation both go through it, so the route set cannot drift between the
// two. schema=true builds the same module set against the bare Server that
// GenerateOpenAPI uses: handlers are only referenced, never invoked, so
// store- and registry-backed dependencies are left nil.

// engineModules returns the modules that register on the bare engine
// (outside the swagger-managed /api groups): the Claude Code status line and
// the notify hooks.
func (s *Server) engineModules(schema bool) []module.Module {
	var quotaMgr statusline.QuotaManager
	if s.quotaManager != nil {
		quotaMgr = s.quotaManager
	}
	status := statusline.NewHandler(s.config, s.loadBalancer, statusline.NewCache(), quotaMgr)

	// Remote middle-layer wiring for /tingly/:scenario hook events.
	// When the bot settings store is reachable we set up:
	//   - channelRegistry: running bots register imbot-backed Channels
	//     (see internal/remote/channel/imchannel)
	//   - interactionRegistry: shared long-poll registry the wait
	//     endpoint reads from
	//   - scenarioRegistry: name → plugin (Phase 1 ships claudecode)
	// Everything stays nil for setups without imbot settings; in that
	// case the notify HTTP module falls back to desktop notifications.
	// Schema generation never builds the registries: it must not spin up
	// remote state just to describe routes.
	notify := notifymodule.NewHandler()
	if sm := s.config.StoreManager(); !schema && sm != nil && sm.ImBotSettings() != nil {
		s.channelRegistry = channel.NewRegistry()
		s.interactionRegistry = interaction.New[interaction.Result](30 * time.Second)
		s.scenarioRegistry = remotescenario.NewRegistry()
		s.scenarioRegistry.Register(claudecode.New(s.interactionRegistry))
		runtime := remotescenario.NewRouteRuntime(s.channelRegistry, sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), RuntimeAuditSink())
		notify = notifymodule.NewHandlerWithRouting(s.scenarioRegistry, s.interactionRegistry, runtime)
	}
	return []module.Module{status, notify}
}

// apiModules returns the modules mounted on the authenticated /api groups
// after the core routes (see UseWebAPIEndpoints), in registration order.
func (s *Server) apiModules(ctx context.Context, schema bool) []module.Module {
	mods := []module.Module{
		s.oauthHandler,
		// Virtual-model management routes — expose registry contents for the
		// Credentials > Virtual Models sub-tab. The providers themselves are
		// served via the standard provider CRUD endpoints (Source=builtin).
		virtualmodelmodule.NewHandler(s.virtualModelService),
		// Runtime memory diagnostics — per-instance memstats + heap profile over
		// the production HTTP surface. Consumed by the duo harness (per-instance
		// leak attribution) and by live incident diagnosis.
		debugmodule.NewHandler(),
	}

	sm := s.config.StoreManager()
	if schema {
		// Schema generation has no store manager; the handler is only referenced.
		mods = append(mods, usagemodule.NewHandler(nil))
	} else if sm != nil {
		mods = append(mods, usagemodule.NewHandler(sm.Usage()))
	}

	// ImBot settings API routes. s.channelRegistry is passed in at
	// construction (not wired later via SetChannelRegistry) so every bot
	// NewHandler brings up — including bots enabled before the server
	// started, which the background sync starts immediately on its own
	// goroutine — registers itself as a remote.channel.Channel reachable from
	// /tingly/:scenario and /api/v1/bots/:bot/*. Passing it after the fact
	// left a startup race where such a bot could finish starting before the
	// registry landed and would then never expose a channel until manually
	// restarted. Schema generation has no registry (s.channelRegistry is nil).
	//
	// Chats bound to a Projects project talk to its coordinator instead of
	// @cc / @tb; the bridge is created now and bound to Projects below.
	var projectsHandler *projectsmodule.Handler
	chatBridge := projectsmodule.NewChatBridge()
	var imbotHandler *imbot.Handler
	if schema {
		// Schema generation must not build a BotManager: its background
		// sync starts every enabled bot.
		mods = append(mods, imbot.NewSchemaHandler())
	} else if h, err := imbot.NewHandler(ctx, s.config, s.channelRegistry, chat.WithProjectRouter(chatBridge)); err != nil {
		logrus.WithError(err).Warn("Failed to create imbotsettings handler, imbot settings APIs will not be available")
	} else {
		imbotHandler = h
		mods = append(mods, imbotHandler)
		// Store handler reference for shutdown
		s.imbotSettingsHandler = imbotHandler
	}

	// Bot interaction API — the general, caller-facing surface for driving a
	// running bot's channel: POST /api/v1/bots/:bot/{notify,interact} and
	// GET /api/v1/bots/:bot/interact/:id. Only registered at runtime when the
	// bot middle layer is wired (channelRegistry + interactionRegistry
	// present); without IM settings there is no channel to drive. Schema
	// generation always registers it with a nil-channel handler so the routes
	// appear in openapi.json. See .design/bot-interaction-api.md.
	if schema {
		mods = append(mods, notifymodule.NewBotAPIHandler(nil, nil, nil))
	} else if s.channelRegistry != nil && s.interactionRegistry != nil {
		// chatManager backs the chat lifecycle endpoints (GET /chats,
		// DELETE, PUT .../disabled) and the outbound blocklist check — it
		// scopes the shared chat store to each bot's platform and chat-id
		// lock. nil when no IM handler is wired, in which case those
		// endpoints report unavailable.
		var chatManager notifymodule.BotChatManager
		if imbotHandler != nil {
			chatManager = newBotChatManager(s.channelRegistry, imbotHandler, chatBridge.Folder)
		}
		mods = append(mods, notifymodule.NewBotAPIHandler(s.channelRegistry, s.interactionRegistry, chatManager, s.config.StoreManager().BotAccess()))
	}

	applyHandler := configapply.NewHandler(s.config)
	// An applied Claude Code setting changes the env and settings Projects
	// threads launch with; tell Projects so its resident processes follow it
	// instead of waiting for their next turn.
	applyHandler.OnAgentConfigChanged(s.projectsConfigChanged)
	mods = append(mods,
		applyHandler,
		// UI-only preferences shared by the browser and desktop UIs
		uiprefs.NewHandler(s.config),
		codeximport.NewHandler(nil, s.config),
		mcpmodule.NewHandler(s.config, s.mcpRuntime),
		// Provider quota API routes — registered unconditionally (nil manager is
		// safe; Handler.available() answers 503 per request) so the routes and
		// their response models always appear in openapi.json regardless of
		// whether quota tracking happens to be configured on this build.
		providerQuotaModule.NewHandler(s.quotaManager, logrus.StandardLogger()),
		limitsmodule.NewHandler(s.config, s.limitsGuard, s.limitsModuleDeps()),
	)

	// Projects: schema generation mounts an in-memory app that never starts.
	// At runtime it keeps its own database in the Projects data dir (--projects-dir) and
	// starts when the flag is on: at boot, or on the first request after the
	// flag is switched on.
	if !schema {
		s.adoptProjectsForRemote()
	}
	// The host previews each listed model's route with the status line's own
	// resolution (PreviewRoute never reads quota, so the quota manager stays
	// out), letting the composer show the real model behind an alias.
	projectsRoutes := statusline.NewHandler(s.config, s.loadBalancer, statusline.NewCache(), nil)
	if app := newProjectsApp(s.config, s.projectsDir, schema, chatBridge, projectsRoutes, s.scenarioHandler()); app != nil {
		start := func() { app.Start(ctx) }
		var chatDisabled func(string) bool
		if sm != nil && sm.RemoteChats() != nil {
			chatDisabled = sm.RemoteChats().IsChatDisabled
		}
		if sm != nil && sm.BotAccess() != nil {
			chatBridge.SetTargetBlocked(sm.BotAccess().IsExternalTargetBlocked)
		}
		chatBridge.Bind(app, s.channelRegistry, s.projectsEnabled, start, chatDisabled)
		projectsHandler = projectsmodule.NewHandler(app, s.projectsEnabled, start)
		mods = append(mods, projectsHandler)
		// Schema generation never starts it, but keeps it so GenerateOpenAPI
		// can close its in-memory database and background loops.
		s.projects = app
		if !schema && s.projectsEnabled() {
			start()
		}
	}

	if schema {
		// Schema generation only references these handlers, so no live token
		// store is required. At runtime they are mounted by
		// UseTokenManagementEndpoints, which does not depend on the UI.
		mods = append(mods, sharing.NewHandler(nil))
	}

	// Team's own API (/api/v2/teams, .design/team-remote-hosts.md): mounted
	// after the modules whose handlers its routes run, which it finds in the
	// engine's route list on first use.
	teamDeps := team.APIDeps{
		Config:             s.config,
		Router:             s.engine,
		RequestListModel:   ModelRequestsResponse{},
		RequestDetailModel: ModelRequestDetail{},
		TraceModel:         TraceDetailResponse{},
	}
	if !schema && sm != nil {
		teamDeps.Teams, teamDeps.Tokens = sm.Team(), sm.APIToken()
	}
	if s.multiLogger != nil {
		action := s.multiLogger.WithSource(obs.LogSourceAction)
		teamDeps.Audit = func(name string, details map[string]any, success bool, message string) {
			action.LogAction(name, details, success, message)
		}
	}
	teamAPI := team.NewAPI(teamDeps)
	mods = append(mods, teamAPI)

	// Credentials → System / Tools (.design/credentials-section.md): reads
	// every secret's metadata; values only through the audited reveal.
	mods = append(mods, s.credentialsModule(schema))

	// Remote hosts (.design/remote-hosts.md): schema generation registers the
	// routes with a nil manager (the gate keeps them unreachable); runtime
	// builds the manager only when the config dir is known. It opens no SSH
	// connection until the flag is on and a request starts it.
	if schema {
		mods = append(mods, remotehostsmodule.NewHandler(s.config, nil, func() bool { return false }))
	} else if s.config.ConfigDir != "" {
		mgr, err := remotehost.NewManager(ctx, s.config.GetRemoteHosts(),
			filepath.Join(s.config.ConfigDir, "remote_hosts.secrets.json"))
		if err != nil {
			logrus.WithError(err).Warn("Remote hosts unavailable")
		} else {
			s.remoteHosts = mgr
			rh := remotehostsmodule.NewHandler(s.config, mgr, s.remoteHostsEnabled)
			rh.SetTeamsEnabled(s.teamRemoteHostsEnabled)
			mods = append(mods, rh)
			// One Projects API for every machine: a remote host's ids reach it
			// through the gateway (D14).
			if projectsHandler != nil {
				projectsHandler.SetGateway(rh.Gateway)
			}
			// Team too: a remote host's Team is `<host>~<team_id>`
			// (.design/team-remote-hosts.md §3).
			teamAPI.SetGateway(rh.TeamGateway)
		}
	}
	// Infer (.design/infer-extension.md): /api/v1/infer/... behind the
	// `_global.infer` switch; schema generation registers it with no service.
	if schema || s.infer == nil {
		mods = append(mods, infermodule.NewHandler(nil, nil))
	} else {
		mods = append(mods, infermodule.NewHandler(s.infer, s.inferEnabled))
	}
	return mods
}
