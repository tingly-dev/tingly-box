package mcp

import (
	"github.com/tingly-dev/tingly-box/internal/mcp/local"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/swagger"
)

// RegisterRoutes registers all MCP configuration routes with swagger documentation
var _ module.Module = (*Handler)(nil)

func (h *Handler) RegisterRoutes(rt *module.Routes) {
	router := rt.V1
	localHandler, transportHandler := h.GetLocalHandler(), h.GetTransportHandler()
	router.POST("/mcp/sources", h.CreateSource, swagger.WithTags("mcp"), swagger.WithRequestModel(typ.MCPSourceConfig{}), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))
	router.PATCH("/mcp/sources/:source_id", h.PatchSource, swagger.WithTags("mcp"), swagger.WithRequestModel(typ.MCPSourceConfig{}), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))
	router.DELETE("/mcp/sources/:source_id", h.DeleteSource, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))
	router.POST("/mcp/sources/:source_id/check", h.CheckSource, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPSourceStatusResponse{}))
	router.POST("/mcp/sources/:source_id/reconnect", h.ReconnectSource, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPSourceStatusResponse{}))
	router.POST("/mcp/profiles/:profile_id/probe", h.ProbeClient, swagger.WithTags("mcp"), swagger.WithDescription("Check initialize, discovery and optional tool call through the actual local MCP gateway"), swagger.WithRequestModel(MCPClientProbeRequest{}), swagger.WithResponseModel(MCPClientProbeResponse{}))
	router.GET("/mcp/routing", h.GetRouting, swagger.WithTags("mcp"), swagger.WithDescription("Effective ordinary-tool and server-tool routes, including discovery status"), swagger.WithResponseModel(MCPRoutingResponse{}))
	router.GET("/webtool/setup", h.GetWebToolSetup, swagger.WithTags("webtool"), swagger.WithDescription("Web Tool rows (source, key state, status) shared by every rule; keys are never returned"), swagger.WithResponseModel(WebToolSetupResponse{}))
	router.PUT("/webtool/setup", h.UpdateWebToolSetup, swagger.WithTags("webtool"), swagger.WithDescription("Set the Web Tool source per tool and its keys (shared by every rule); an empty key removes it"), swagger.WithRequestModel(WebToolSetupRequest{}), swagger.WithResponseModel(WebToolSetupResponse{}))
	router.POST("/webtool/proxy/test", h.TestWebToolProxy, swagger.WithTags("webtool"), swagger.WithDescription("Fetch a known URL through a candidate Web Tool proxy without saving it"), swagger.WithRequestModel(WebToolProxyTestRequest{}), swagger.WithResponseModel(WebToolProxyTestResponse{}))
	router.POST("/webtool/test", h.TestWebTool, swagger.WithTags("webtool"), swagger.WithDescription("Run one real Web Tool call with a candidate source/key without saving it"), swagger.WithRequestModel(WebToolTestRequest{}), swagger.WithResponseModel(WebToolTestResponse{}))
	router.GET("/mcp/catalog", h.GetCatalog, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPCatalogResponse{}))
	router.POST("/mcp/tools/call", h.CallTool, swagger.WithTags("mcp"), swagger.WithRequestModel(MCPToolCallRequest{}), swagger.WithResponseModel(MCPToolCallResponse{}))
	router.GET("/mcp/profiles", h.ListProfiles, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPProfilesResponse{}))
	router.PUT("/mcp/profiles/:profile_id", h.SaveProfile, swagger.WithTags("mcp"), swagger.WithRequestModel(typ.MCPProfile{}), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))
	router.DELETE("/mcp/profiles/:profile_id", h.DeleteProfile, swagger.WithTags("mcp"), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))
	router.POST("/mcp/default-retirement/ack", h.AckDefaultRetirement, swagger.WithTags("mcp"), swagger.WithDescription("Dismiss the one-time notice about Default-profile exclusions kept global after the Default profile was retired"), swagger.WithResponseModel(MCPRuntimeConfigResponse{}))

	router.GET("/mcp/config", h.GetMCPRuntimeConfig,
		swagger.WithDescription("Get global MCP runtime configuration"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(MCPRuntimeConfigResponse{}),
	)

	router.PUT("/mcp/config", h.SetMCPRuntimeConfig,
		swagger.WithDescription("Set global MCP runtime configuration"),
		swagger.WithTags("mcp"),
		swagger.WithRequestModel(MCPRuntimeConfigRequest{}),
		swagger.WithResponseModel(MCPRuntimeConfigResponse{}),
	)

	router.GET("/mcp/clients", localHandler.ListClients,
		swagger.WithDescription("List all registered MCP clients"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(local.ClientListResponse{}),
	)

	router.POST("/mcp/client", localHandler.CreateClient,
		swagger.WithDescription("Register a new MCP client"),
		swagger.WithTags("mcp"),
		swagger.WithRequestModel(local.CreateClientRequest{}),
		swagger.WithResponseModel(local.ClientResponse{}),
	)

	router.GET("/mcp/client/:id", localHandler.GetClient,
		swagger.WithDescription("Get a specific MCP client by ID"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(local.ClientResponse{}),
	)

	router.PUT("/mcp/client/:id", localHandler.UpdateClient,
		swagger.WithDescription("Update an MCP client configuration"),
		swagger.WithTags("mcp"),
		swagger.WithRequestModel(local.UpdateClientRequest{}),
		swagger.WithResponseModel(local.ClientResponse{}),
	)

	router.DELETE("/mcp/client/:id", localHandler.DeleteClient,
		swagger.WithDescription("Remove an MCP client"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(local.ClientResponse{}),
	)

	router.POST("/mcp/client/:id/reconnect", localHandler.ReconnectClient,
		swagger.WithDescription("Reconnect an MCP client"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(local.ClientResponse{}),
	)

	router.GET("/mcp/install/:name", localHandler.GetInstallCommand,
		swagger.WithDescription("Get MCP install command for a client"),
		swagger.WithTags("mcp"),
		swagger.WithResponseModel(local.InstallCommandResponse{}),
	)

	// Tool execution endpoint for testing
	router.POST("/mcp/execute", localHandler.ExecuteTool,
		swagger.WithDescription("Execute an MCP tool for testing"),
		swagger.WithTags("mcp"),
		swagger.WithRequestModel(local.ExecuteToolRequest{}),
		swagger.WithResponseModel(local.ExecuteToolResponse{}),
	)

	// MCP Transport endpoints: what an agent connects to. They sit outside the
	// user-authenticated group so the MCP token, which opens nothing else,
	// is enough (rt.MCPAuth also accepts the user token).
	if transportHandler != nil {
		public, auth := rt.Public, swagger.WithMiddleware(rt.MCPAuth)
		if rt.MCPAuth == nil || public == nil {
			// Hosts that do not provide MCP auth keep the user-authenticated group.
			public, auth = router, func(*swagger.RouteConfig) {}
		}
		public.POST("/mcp/:client_name", transportHandler.HandleMCP, auth,
			swagger.WithDescription("MCP HTTP transport endpoint"),
			swagger.WithTags("mcp-transport"),
		)
		// Some MCP clients perform GET-based health checks or negotiate streamable HTTP on the base endpoint.
		// Keep GET on the same path to maximize compatibility.
		public.GET("/mcp/:client_name", transportHandler.HandleMCP, auth,
			swagger.WithDescription("MCP HTTP transport endpoint (GET compatibility)"),
			swagger.WithTags("mcp-transport"),
		)

		public.DELETE("/mcp/:client_name", transportHandler.HandleMCP, auth, swagger.WithTags("mcp-transport"))

		public.GET("/mcp/:client_name/stream", transportHandler.HandleMCPStream, auth,
			swagger.WithDescription("MCP SSE transport endpoint"),
			swagger.WithTags("mcp-transport"),
		)
	}
}
