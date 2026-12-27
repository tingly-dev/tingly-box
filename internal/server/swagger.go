package server

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	guardrailsmodule "github.com/tingly-dev/tingly-box/internal/server/module/guardrails"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

// GenerateOpenAPI creates the OpenAPI v3 schema from route registration
// alone. It is side-effect free: it reads no config file, opens no database,
// runs no migrations, starts no bots, schedulers or listeners and writes no
// files. The schema is described against an in-memory config that has no
// config dir and no store manager, so the result does not depend on the
// machine's ~/.tingly-box (the server URL uses the default port).
func GenerateOpenAPI() (string, error) {
	// Set gin to release mode to suppress debug output
	gin.SetMode(gin.ReleaseMode)

	cfg := &config.Config{ServerPort: constant.DefaultServerPort}

	// Create a fresh gin engine
	engine := gin.New()

	// Create a minimal server instance for route registration
	server := &Server{
		engine: engine,
		config: cfg,
		schema: true,
		// webHandler/guardrailsHandler need no live logger/token-manager
		// wiring for schema generation — their handlers are only referenced
		// (never invoked) here.
		webHandler: NewWebHandler(WebDeps{Config: cfg}),
		// An explicit runtime, so it can be closed below; otherwise the MCP
		// module creates one whose session sweeper outlives the call. (The
		// bare config has no MCP runtime config, and NewRuntime returns nil
		// for a nil one, so hand it an empty one.)
		mcpRuntime: mcpruntime.NewRuntime(func() *typ.MCPRuntimeConfig { return &typ.MCPRuntimeConfig{} }),
	}
	// Release what route registration had to build: the MCP runtime's
	// sweeper and the never-started Projects app (in-memory database,
	// agent engine and pool loops).
	defer func() {
		server.mcpRuntime.Close()
		if server.projects != nil {
			if err := server.projects.Close(); err != nil {
				logrus.WithError(err).Warn("swagger: failed to close the schema-only Projects app")
			}
		}
	}()
	server.guardrailsHandler = guardrailsmodule.NewHandler(guardrailsmodule.Deps{
		Config:             cfg,
		Runtime:            server,
		GuardrailsConfigMu: &server.guardrailsConfigMu,
	})

	// Create route manager
	manager := swagger.NewRouteManager(engine)

	// Register all routes using the same logic as the running server
	registerAllAPIRoutes(manager, server)

	// Generate and return OpenAPI v3 JSON
	spec, err := manager.GenerateOpenAPI(swagger.VersionV3)
	if err != nil {
		return "", err
	}
	// Every route the remote-hosts gateways front declares how they treat it
	// (projects.WithRemoteClass, .design/remote-hosts.md D16); one that does
	// not fails code generation.
	for _, g := range []struct{ base, under string }{{"/api/v1", "/projects"}, {"/api/v2", "/teams"}} {
		if err := projectsapp.CheckRemoteClasses(spec, g.base, g.under); err != nil {
			return "", err
		}
	}
	return spec, nil
}

// registerAllAPIRoutes registers all API routes for OpenAPI generation without
// starting the server. It mounts the same module set as the running server
// (see engineModules / apiModules).
func registerAllAPIRoutes(manager *swagger.RouteManager, s *Server) {
	engineMods := s.engineModules(true)
	module.Mount(&module.Routes{Engine: s.engine}, engineMods...)

	rt := s.UseWebAPIEndpoints(manager)
	module.Mount(rt, s.apiModules(context.Background(), true)...)
}
