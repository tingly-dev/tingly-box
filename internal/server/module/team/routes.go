package team

import (
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/limits"
	"github.com/tingly-dev/tingly-box/internal/server/module/mcp"
	"github.com/tingly-dev/tingly-box/internal/server/module/provider"
	"github.com/tingly-dev/tingly-box/internal/server/module/providerquota"
	"github.com/tingly-dev/tingly-box/internal/server/module/rule"
	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/server/module/sharing"
	"github.com/tingly-dev/tingly-box/internal/server/module/usage"
	"github.com/tingly-dev/tingly-box/swagger"
)

var _ module.Module = (*API)(nil)

// UsageStatsQuery is the query of GET /teams/{team_id}/usage/stats: the
// borrowed /usage/stats filters without scenario and team_id, which the path
// decides.
type UsageStatsQuery struct {
	GroupBy   string `form:"group_by" description:"model | provider | scenario | rule | user | team_user | daily | hourly"`
	StartTime string `form:"start_time" description:"Start time (RFC3339)"`
	EndTime   string `form:"end_time" description:"End time (RFC3339)"`
	Provider  string `form:"provider"`
	Model     string `form:"model"`
	RuleUUID  string `form:"rule_uuid"`
	UserID    string `form:"user_id"`
	Status    string `form:"status"`
	SortBy    string `form:"sort_by"`
	SortOrder string `form:"sort_order"`
	Limit     int    `form:"limit"`
	Offset    int    `form:"offset"`
}

// UsageRecordsQuery is the query of GET /teams/{team_id}/usage/records.
type UsageRecordsQuery struct {
	StartTime string `form:"start_time" description:"Start time (RFC3339)"`
	EndTime   string `form:"end_time" description:"End time (RFC3339)"`
	Provider  string `form:"provider"`
	Model     string `form:"model"`
	UserID    string `form:"user_id"`
	Status    string `form:"status"`
	Limit     int    `form:"limit"`
	Offset    int    `form:"offset"`
}

// RequestsQuery is the query of GET /teams/{team_id}/requests.
type RequestsQuery struct {
	Limit    int    `form:"limit" description:"Maximum number of requests (default 100, max 1000)"`
	Provider string `form:"provider" description:"Exact provider filter"`
	Status   string `form:"status" description:"Exact HTTP status filter"`
}

// KeysQuery is the query of the key lists.
type KeysQuery struct {
	Enabled string `form:"enabled" description:"true | false"`
	Limit   int    `form:"limit"`
	Offset  int    `form:"offset"`
}

// TeamLimitsQuery picks the Team's whole-team or per-member policy.
type TeamLimitsQuery struct {
	Kind string `form:"kind" binding:"required" description:"team | team_member"`
}

// RegisterRoutes mounts the Team API on a /api/v2 group of its own, so a
// middleware in front of Team (the remote-hosts gateway) applies to Team's
// routes and nothing else.
func (a *API) RegisterRoutes(rt *module.Routes) {
	g := rt.Manager.NewGroup("api", "v2", "")
	if rt.UserAuth != nil {
		g.Router.Use(rt.UserAuth)
	}
	if a.gateway != nil {
		g.Router.Use(a.gateway)
	}
	tags := swagger.WithTags("teams")

	// Teams.
	g.GET("/teams", a.crud.List, tags,
		swagger.WithDescription("List teams"),
		swagger.WithResponseModel(TeamListResponse{}))
	g.POST("/teams", a.crud.Create, tags,
		swagger.WithDescription("Create a team"),
		swagger.WithRequestModel(CreateRequest{}),
		swagger.WithResponseModel(TeamInfo{}))
	g.PUT("/teams/:team_id", a.crud.Update, tags,
		swagger.WithDescription("Rename a team"),
		swagger.WithRequestModel(UpdateRequest{}),
		swagger.WithResponseModel(TeamInfo{}))
	g.DELETE("/teams/:team_id", a.crud.Delete, tags,
		swagger.WithDescription("Delete an empty, non-default team"))
	g.PUT("/teams/:team_id/enable", a.crud.Enable, tags,
		swagger.WithDescription("Enable a team and its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}))
	g.PUT("/teams/:team_id/disable", a.crud.Disable, tags,
		swagger.WithDescription("Disable a team and all of its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}))
	g.POST("/teams/:team_id/duplicate", a.crud.Duplicate, tags,
		swagger.WithDescription("Duplicate a team's routing into a new team; sharing keys are not copied"),
		swagger.WithRequestModel(TeamDuplicateRequest{}),
		swagger.WithResponseModel(TeamInfo{}))

	// Rules: the team's routing scope, derived from the path.
	g.GET("/teams/:team_id/rules", a.listRules, tags,
		swagger.WithDescription("List the team's rules"),
		swagger.WithResponseModel(rule.RulesResponse{}))
	g.POST("/teams/:team_id/rules", a.createRule, tags,
		swagger.WithDescription("Add a rule to the team (its scenario is the team's)"),
		swagger.WithRequestModel(rule.CreateRuleRequest{}),
		swagger.WithResponseModel(rule.UpdateRuleResponse{}))
	g.PUT("/teams/:team_id/rules/:rule_id", a.updateRule, tags,
		swagger.WithDescription("Update one of the team's rules"),
		swagger.WithRequestModel(rule.UpdateRuleRequest{}),
		swagger.WithResponseModel(rule.UpdateRuleResponse{}))
	g.DELETE("/teams/:team_id/rules/:rule_id", a.deleteRule, tags,
		swagger.WithDescription("Delete one of the team's rules"),
		swagger.WithResponseModel(rule.DeleteRuleResponse{}))
	g.POST("/teams/:team_id/rules/reorder", a.reorderRules, tags,
		swagger.WithDescription("Reorder the team's rules"),
		swagger.WithRequestModel(rule.ReorderRulesRequest{}),
		swagger.WithResponseModel(rule.RulesResponse{}))

	// Scenario settings (plugins, flags) of the team's scope.
	g.GET("/teams/:team_id/scenario", a.withScenario(tgScenario), tags,
		swagger.WithDescription("The team's scenario settings"),
		swagger.WithResponseModel(scenario.ScenarioResponse{}))
	g.PUT("/teams/:team_id/scenario", a.setScenarioConfig, tags,
		swagger.WithDescription("Save the team's scenario settings"),
		swagger.WithRequestModel(scenario.ScenarioUpdateRequest{}),
		swagger.WithResponseModel(scenario.ScenarioUpdateResponse{}))
	g.GET("/teams/:team_id/flags", a.withScenario(tgFlags), tags,
		swagger.WithDescription("The team's scenario flags"),
		swagger.WithResponseModel(scenario.ScenarioFlagsResponse{}))
	g.GET("/teams/:team_id/string-flags/:flag", a.withScenario(tgStringFlag), tags,
		swagger.WithDescription("One string flag of the team's scenario"),
		swagger.WithResponseModel(scenario.ScenarioFlagResponse{}))
	g.PUT("/teams/:team_id/string-flags/:flag", a.withScenario(tgStringSet), tags,
		swagger.WithDescription("Set one string flag of the team's scenario"),
		swagger.WithRequestModel(scenario.ScenarioStringFlagUpdateRequest{}),
		swagger.WithResponseModel(scenario.ScenarioFlagResponse{}))

	// Sharing Keys.
	g.GET("/teams/keys", a.listAllKeys, tags,
		swagger.WithDescription("Every team's sharing keys"),
		swagger.WithQueryModel(KeysQuery{}),
		swagger.WithResponseModel(sharing.TokenListResponse{}))
	g.GET("/teams/keys/limits", a.listKeyLimits, tags,
		swagger.WithDescription("Per-key limit policies of every sharing key"),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}))
	g.GET("/teams/:team_id/keys", a.listKeys, tags,
		swagger.WithDescription("The team's sharing keys"),
		swagger.WithQueryModel(KeysQuery{}),
		swagger.WithResponseModel(sharing.TokenListResponse{}))
	g.POST("/teams/:team_id/keys", a.createKey, tags,
		swagger.WithDescription("Create a sharing key in the team; the plaintext key is returned once"),
		swagger.WithRequestModel(sharing.TokenCreateRequest{}),
		swagger.WithResponseModel(sharing.TokenCreateResponse{}))
	g.DELETE("/teams/:team_id/keys/:token_id", a.onKey(tgKeyDelete), tags,
		swagger.WithDescription("Delete one of the team's sharing keys"))
	g.PUT("/teams/:team_id/keys/:token_id/enable", a.onKey(tgKeyEnable), tags,
		swagger.WithDescription("Enable one of the team's sharing keys"))
	g.PUT("/teams/:team_id/keys/:token_id/disable", a.onKey(tgKeyDisable), tags,
		swagger.WithDescription("Disable one of the team's sharing keys"))
	g.PUT("/teams/:team_id/keys/:token_id/move", a.onKey(tgKeyMove), tags,
		swagger.WithDescription("Move one of the team's sharing keys to another enabled team"),
		swagger.WithRequestModel(sharing.TokenMoveRequest{}),
		swagger.WithResponseModel(sharing.APITokenInfo{}))
	g.PUT("/teams/:team_id/keys/:token_id/permissions/:permission", a.onKey(tgKeyGrant), tags,
		swagger.WithDescription("Grant a permission to one of the team's sharing keys"),
		swagger.WithResponseModel(sharing.APITokenInfo{}))
	g.DELETE("/teams/:team_id/keys/:token_id/permissions/:permission", a.onKey(tgKeyRevoke), tags,
		swagger.WithDescription("Revoke a permission from one of the team's sharing keys"),
		swagger.WithResponseModel(sharing.APITokenInfo{}))
	g.GET("/teams/:team_id/keys/:token_id/limits", a.getKeyLimit, tags,
		swagger.WithDescription("The limit policy of one of the team's sharing keys"),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}))
	g.PUT("/teams/:team_id/keys/:token_id/limits", a.setKeyLimit, tags,
		swagger.WithDescription("Set the limit policy of one of the team's sharing keys; empty limits delete it"),
		swagger.WithRequestModel(limits.LimitPolicyUpsertRequest{}),
		swagger.WithResponseModel(limits.LimitPolicyResponse{}))

	// Team limits.
	g.GET("/teams/:team_id/limits", a.listTeamLimits, tags,
		swagger.WithDescription("The team's whole-team (team) or per-member (team_member) limit policy"),
		swagger.WithQueryModel(TeamLimitsQuery{}),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}))
	g.PUT("/teams/:team_id/limits/:kind", a.setTeamLimit, tags,
		swagger.WithDescription("Set the team's team or team_member limit policy; empty limits delete it"),
		swagger.WithRequestModel(limits.LimitPolicyUpsertRequest{}),
		swagger.WithResponseModel(limits.LimitPolicyResponse{}))
	g.GET("/teams/limits/status", a.passthrough(tgLimitsStatus), tags,
		swagger.WithDescription("Live state of every configured limit on this machine"),
		swagger.WithResponseModel(limits.LimitsStatusResponse{}))

	// Usage and request logs of the team's scope.
	g.GET("/teams/:team_id/usage/records", a.inScope(tgUsageRecords), tags,
		swagger.WithDescription("The team's usage records"),
		swagger.WithQueryModel(UsageRecordsQuery{}),
		swagger.WithResponseModel(usage.UsageRecordsResponse{}))
	g.GET("/teams/:team_id/usage/stats", a.inScope(tgUsageStats), tags,
		swagger.WithDescription("The team's usage statistics"),
		swagger.WithQueryModel(UsageStatsQuery{}),
		swagger.WithResponseModel(usage.UsageStatsResponse{}))
	g.GET("/teams/:team_id/requests", a.inScope(tgRequests), tags,
		swagger.WithDescription("The team's recent model requests"),
		swagger.WithQueryModel(RequestsQuery{}),
		swagger.WithResponseModel(a.models.RequestListModel))
	g.GET("/teams/:team_id/requests/:request_id", a.getRequest, tags,
		swagger.WithDescription("One of the team's model requests, with its event timeline"),
		swagger.WithResponseModel(a.models.RequestDetailModel))
	g.GET("/teams/:team_id/requests/:request_id/trace", a.getTrace, tags,
		swagger.WithDescription("The trace of one of the team's model requests"),
		swagger.WithResponseModel(a.models.TraceModel))

	// The machine's provider catalog, read-only: what a team rule can route to.
	g.GET("/teams/catalog/providers", a.passthrough(tgProviders), tags,
		swagger.WithDescription("Providers a team rule can route to (secrets masked)"),
		swagger.WithResponseModel(provider.ProvidersResponse{}))
	g.GET("/teams/catalog/providers/:uuid", a.passthrough(tgProvider, "uuid"), tags,
		swagger.WithDescription("One provider (secrets masked)"),
		swagger.WithResponseModel(provider.ProviderResponse{}))
	g.GET("/teams/catalog/providers/:uuid/models", a.passthrough(tgModels, "uuid"), tags,
		swagger.WithDescription("A provider's models"),
		swagger.WithResponseModel(provider.ProviderModelsResponse{}))
	g.POST("/teams/catalog/providers/:uuid/models", a.passthrough(tgModelsFetch, "uuid"), tags,
		swagger.WithDescription("Refetch a provider's models from upstream"),
		swagger.WithQuery("force_upstream", "bool", "Attempt the upstream models endpoint even when normally skipped"),
		swagger.WithResponseModel(provider.ProviderModelsResponse{}))
	g.POST("/teams/catalog/provider-quota", a.passthrough(tgQuota), tags,
		swagger.WithDescription("Quota of the given providers"),
		swagger.WithRequestModel(providerquota.BatchGetQuotaRequest{}),
		swagger.WithResponseModel(providerquota.BatchGetQuotaResponse{}))
	g.POST("/teams/catalog/provider-quota/:uuid/refresh", a.passthrough(tgQuotaRefresh, "uuid"), tags,
		swagger.WithDescription("Refresh one provider's quota from upstream"),
		swagger.WithResponseModel(quota.ProviderUsage{}))
	g.GET("/teams/catalog/rule-flags", a.passthrough(tgRuleFlags), tags,
		swagger.WithDescription("The rule flag registry"),
		swagger.WithResponseModel(rule.FlagRegistryResponse{}))
	g.GET("/teams/catalog/mcp", a.passthrough(tgMCPConfig), tags,
		swagger.WithDescription("MCP runtime config (profiles a team can use)"),
		swagger.WithResponseModel(mcp.MCPRuntimeConfigResponse{}))
	g.GET("/teams/catalog/webtool", a.passthrough(tgWebTool), tags,
		swagger.WithDescription("Web Tool setup shared by every rule; keys are never returned"),
		swagger.WithResponseModel(mcp.WebToolSetupResponse{}))
}
