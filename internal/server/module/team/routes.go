package team

import (
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/limits"
	"github.com/tingly-dev/tingly-box/internal/server/module/mcp"
	"github.com/tingly-dev/tingly-box/internal/server/module/provider"
	"github.com/tingly-dev/tingly-box/internal/server/module/providerquota"
	"github.com/tingly-dev/tingly-box/internal/server/module/rule"
	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/server/module/sharing"
	"github.com/tingly-dev/tingly-box/internal/server/module/usage"
	"github.com/tingly-dev/tingly-box/projects"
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

// MemberUsageStatsQuery is the query of the member usage statistics: usage
// recorded under the Team (T6), grouped by member or by what they used.
type MemberUsageStatsQuery struct {
	GroupBy   string `form:"group_by" binding:"required" description:"team_user | user | model | provider"`
	StartTime string `form:"start_time" description:"Start time (RFC3339)"`
	EndTime   string `form:"end_time" description:"End time (RFC3339)"`
	Provider  string `form:"provider"`
	Model     string `form:"model"`
	Scenario  string `form:"scenario"`
	UserID    string `form:"user_id" description:"One member (a key's user_id)"`
	Status    string `form:"status"`
	SortBy    string `form:"sort_by"`
	SortOrder string `form:"sort_order"`
	Limit     int    `form:"limit"`
	Offset    int    `form:"offset"`
}

// MemberUsageSeriesQuery is the query of a Team's member usage time series.
type MemberUsageSeriesQuery struct {
	Interval  string `form:"interval" description:"5m | minute | hour | day | week"`
	StartTime string `form:"start_time" description:"Start time (RFC3339)"`
	EndTime   string `form:"end_time" description:"End time (RFC3339)"`
	Provider  string `form:"provider"`
	Model     string `form:"model"`
	Scenario  string `form:"scenario"`
	UserID    string `form:"user_id" description:"One member (a key's user_id)"`
}

// MemberUsageRecordsQuery is the query of a Team's member usage records.
type MemberUsageRecordsQuery struct {
	StartTime string `form:"start_time" description:"Start time (RFC3339)"`
	EndTime   string `form:"end_time" description:"End time (RFC3339)"`
	Provider  string `form:"provider"`
	Model     string `form:"model"`
	Scenario  string `form:"scenario"`
	UserID    string `form:"user_id" description:"One member (a key's user_id)"`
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
	// Every Team route declares how the remote-hosts gateway treats it
	// (projects.WithRemoteClass, .design/remote-hosts.md D16); codegen fails
	// on one that does not.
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
		swagger.WithResponseModel(TeamListResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.POST("/teams", a.crud.Create, tags,
		swagger.WithDescription("Create a team"),
		swagger.WithRequestModel(CreateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.PUT("/teams/:team_id", a.crud.Update, tags,
		swagger.WithDescription("Rename a team"),
		swagger.WithRequestModel(UpdateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.DELETE("/teams/:team_id", a.crud.Delete, tags,
		swagger.WithDescription("Delete an empty, non-default team"),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/enable", a.crud.Enable, tags,
		swagger.WithDescription("Enable a team and its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.PUT("/teams/:team_id/disable", a.crud.Disable, tags,
		swagger.WithDescription("Disable a team and all of its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.POST("/teams/:team_id/duplicate", a.crud.Duplicate, tags,
		swagger.WithDescription("Duplicate a team's routing into a new team; sharing keys are not copied"),
		swagger.WithRequestModel(TeamDuplicateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))

	// Rules: the team's routing scope, derived from the path.
	g.GET("/teams/:team_id/rules", a.listRules, tags,
		swagger.WithDescription("List the team's rules"),
		swagger.WithResponseModel(rule.RulesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/:team_id/rules", a.createRule, tags,
		swagger.WithDescription("Add a rule to the team (its scenario is the team's)"),
		swagger.WithRequestModel(rule.CreateRuleRequest{}),
		swagger.WithResponseModel(rule.UpdateRuleResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/rules/:rule_id", a.updateRule, tags,
		swagger.WithDescription("Update one of the team's rules"),
		swagger.WithRequestModel(rule.UpdateRuleRequest{}),
		swagger.WithResponseModel(rule.UpdateRuleResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.DELETE("/teams/:team_id/rules/:rule_id", a.deleteRule, tags,
		swagger.WithDescription("Delete one of the team's rules"),
		swagger.WithResponseModel(rule.DeleteRuleResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/:team_id/rules/reorder", a.reorderRules, tags,
		swagger.WithDescription("Reorder the team's rules"),
		swagger.WithRequestModel(rule.ReorderRulesRequest{}),
		swagger.WithResponseModel(rule.RulesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))

	// Scenario settings (plugins, flags) of the team's scope.
	g.GET("/teams/:team_id/scenario", a.withScenario(tgScenario), tags,
		swagger.WithDescription("The team's scenario settings"),
		swagger.WithResponseModel(scenario.ScenarioResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/scenario", a.setScenarioConfig, tags,
		swagger.WithDescription("Save the team's scenario settings"),
		swagger.WithRequestModel(scenario.ScenarioUpdateRequest{}),
		swagger.WithResponseModel(scenario.ScenarioUpdateResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/flags", a.withScenario(tgFlags), tags,
		swagger.WithDescription("The team's scenario flags"),
		swagger.WithResponseModel(scenario.ScenarioFlagsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/string-flags/:flag", a.withScenario(tgStringFlag), tags,
		swagger.WithDescription("One string flag of the team's scenario"),
		swagger.WithResponseModel(scenario.ScenarioFlagResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/string-flags/:flag", a.withScenario(tgStringSet), tags,
		swagger.WithDescription("Set one string flag of the team's scenario"),
		swagger.WithRequestModel(scenario.ScenarioStringFlagUpdateRequest{}),
		swagger.WithResponseModel(scenario.ScenarioFlagResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))

	// Sharing Keys.
	g.GET("/teams/keys", a.listAllKeys, tags,
		swagger.WithDescription("Every team's sharing keys"),
		swagger.WithQueryModel(KeysQuery{}),
		swagger.WithResponseModel(sharing.TokenListResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.GET("/teams/keys/limits", a.listKeyLimits, tags,
		swagger.WithDescription("Per-key limit policies of every sharing key"),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/keys", a.listKeys, tags,
		swagger.WithDescription("The team's sharing keys"),
		swagger.WithQueryModel(KeysQuery{}),
		swagger.WithResponseModel(sharing.TokenListResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.POST("/teams/:team_id/keys", a.createKey, tags,
		swagger.WithDescription("Create a sharing key in the team; the plaintext key is returned once"),
		swagger.WithRequestModel(sharing.TokenCreateRequest{}),
		swagger.WithResponseModel(sharing.TokenCreateResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.DELETE("/teams/:team_id/keys/:key_id", a.onKey(tgKeyDelete), tags,
		swagger.WithDescription("Delete one of the team's sharing keys"),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/keys/:key_id/enable", a.onKey(tgKeyEnable), tags,
		swagger.WithDescription("Enable one of the team's sharing keys"),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/keys/:key_id/disable", a.onKey(tgKeyDisable), tags,
		swagger.WithDescription("Disable one of the team's sharing keys"),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/keys/:key_id/move", a.onKey(tgKeyMove), tags,
		swagger.WithDescription("Move one of the team's sharing keys to another enabled team"),
		swagger.WithRequestModel(sharing.TokenMoveRequest{}),
		swagger.WithResponseModel(sharing.APITokenInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.PUT("/teams/:team_id/keys/:key_id/permissions/:permission", a.onKey(tgKeyGrant), tags,
		swagger.WithDescription("Grant a permission to one of the team's sharing keys"),
		swagger.WithResponseModel(sharing.APITokenInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.DELETE("/teams/:team_id/keys/:key_id/permissions/:permission", a.onKey(tgKeyRevoke), tags,
		swagger.WithDescription("Revoke a permission from one of the team's sharing keys"),
		swagger.WithResponseModel(sharing.APITokenInfo{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.POST("/teams/:team_id/keys/:key_id/reveal", a.revealKey, tags,
		swagger.WithDescription("One of the team's key strings; recorded in the action log"),
		swagger.WithResponseModel(KeyRevealResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/:team_id/keys/:key_id/regenerate", a.onKey(tgKeyRegen), tags,
		swagger.WithDescription("Give one of the team's sharing keys a new key string; the old one stops working"),
		swagger.WithResponseModel(sharing.TokenCreateResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.GET("/teams/:team_id/keys/:key_id/limits", a.getKeyLimit, tags,
		swagger.WithDescription("The limit policy of one of the team's sharing keys"),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/keys/:key_id/limits", a.setKeyLimit, tags,
		swagger.WithDescription("Set the limit policy of one of the team's sharing keys; empty limits delete it"),
		swagger.WithRequestModel(limits.LimitPolicyUpsertRequest{}),
		swagger.WithResponseModel(limits.LimitPolicyResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))

	// Team limits.
	g.GET("/teams/:team_id/limits", a.listTeamLimits, tags,
		swagger.WithDescription("The team's whole-team (team) or per-member (team_member) limit policy"),
		swagger.WithQueryModel(TeamLimitsQuery{}),
		swagger.WithResponseModel(limits.LimitPoliciesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.PUT("/teams/:team_id/limits/:kind", a.setTeamLimit, tags,
		swagger.WithDescription("Set the team's team or team_member limit policy; empty limits delete it"),
		swagger.WithRequestModel(limits.LimitPolicyUpsertRequest{}),
		swagger.WithResponseModel(limits.LimitPolicyResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/limits/status", a.passthrough(tgLimitsStatus), tags,
		swagger.WithDescription("Live state of every configured limit on this machine"),
		swagger.WithResponseModel(limits.LimitsStatusResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))

	// Member usage: what the Team's keys used, by the Team each request was
	// recorded under (T6); the routes below it are the Team's routing scope.
	g.GET("/teams/members/usage/stats", a.members(tgUsageStats), tags,
		swagger.WithDescription("Usage recorded under every team, grouped by member or by what they used"),
		swagger.WithQueryModel(MemberUsageStatsQuery{}),
		swagger.WithResponseModel(usage.UsageStatsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/members/usage/stats", a.members(tgUsageStats), tags,
		swagger.WithDescription("Usage recorded under the team, grouped by member or by what they used"),
		swagger.WithQueryModel(MemberUsageStatsQuery{}),
		swagger.WithResponseModel(usage.UsageStatsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/members/usage/timeseries", a.members(tgUsageSeries), tags,
		swagger.WithDescription("Usage recorded under the team, over time"),
		swagger.WithQueryModel(MemberUsageSeriesQuery{}),
		swagger.WithResponseModel(usage.TimeSeriesResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/members/usage/performance", a.members(tgUsagePerf), tags,
		swagger.WithDescription("Response performance (TTFT, output TPS, latency percentiles) of usage recorded under the team"),
		swagger.WithQueryModel(MemberUsageSeriesQuery{}),
		swagger.WithResponseModel(usage.PerformanceSummaryResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/members/usage/records", a.members(tgUsageRecords), tags,
		swagger.WithDescription("Usage records recorded under the team"),
		swagger.WithQueryModel(MemberUsageRecordsQuery{}),
		swagger.WithResponseModel(usage.UsageRecordsResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))

	// Usage and request logs of the team's scope.
	g.GET("/teams/:team_id/usage/activity", a.inScope(tgActivity), tags,
		swagger.WithDescription("Latest request and counts since start_time for this team"),
		swagger.WithQueryConfig("start_time", swagger.QueryParamConfig{Name: "start_time", Type: "string", Required: true, Description: "RFC3339 start time"}),
		swagger.WithResponseModel(db.TeamActivity{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/http-logs", a.inScope(tgHTTPLogs), tags,
		swagger.WithDescription("HTTP access logs recorded for this team"),
		swagger.WithQuery("limit", "integer", "Maximum number of entries"),
		swagger.WithResponseModel(TeamHTTPLogs{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/usage/records", a.inScope(tgUsageRecords), tags,
		swagger.WithDescription("The team's usage records"),
		swagger.WithQueryModel(UsageRecordsQuery{}),
		swagger.WithResponseModel(usage.UsageRecordsResponse{}),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.GET("/teams/:team_id/usage/stats", a.inScope(tgUsageStats), tags,
		swagger.WithDescription("The team's usage statistics"),
		swagger.WithQueryModel(UsageStatsQuery{}),
		swagger.WithResponseModel(usage.UsageStatsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/:team_id/requests", a.inScope(tgRequests), tags,
		swagger.WithDescription("The team's recent model requests"),
		swagger.WithQueryModel(RequestsQuery{}),
		swagger.WithResponseModel(a.models.RequestListModel),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.GET("/teams/:team_id/requests/:request_id", a.getRequest, tags,
		swagger.WithDescription("One of the team's model requests, with its event timeline"),
		swagger.WithResponseModel(a.models.RequestDetailModel),
		projects.WithRemoteClass(projects.RemoteRewrite))
	g.GET("/teams/:team_id/requests/:request_id/trace", a.getTrace, tags,
		swagger.WithDescription("The trace of one of the team's model requests"),
		swagger.WithResponseModel(a.models.TraceModel),
		projects.WithRemoteClass(projects.RemotePlain))

	// The machine's provider catalog, read-only: what a team rule can route to.
	g.GET("/teams/catalog/providers", a.passthrough(tgProviders), tags,
		swagger.WithDescription("Providers a team rule can route to (secrets masked)"),
		swagger.WithResponseModel(provider.ProvidersResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/catalog/providers/:uuid", a.passthrough(tgProvider, "uuid"), tags,
		swagger.WithDescription("One provider (secrets masked)"),
		swagger.WithResponseModel(provider.ProviderResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/catalog/providers/:uuid/models", a.passthrough(tgModels, "uuid"), tags,
		swagger.WithDescription("A provider's models"),
		swagger.WithResponseModel(provider.ProviderModelsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/catalog/providers/:uuid/models", a.passthrough(tgModelsFetch, "uuid"), tags,
		swagger.WithDescription("Refetch a provider's models from upstream"),
		swagger.WithQuery("force_upstream", "bool", "Attempt the upstream models endpoint even when normally skipped"),
		swagger.WithResponseModel(provider.ProviderModelsResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/catalog/provider-quota", a.passthrough(tgQuota), tags,
		swagger.WithDescription("Quota of the given providers"),
		swagger.WithRequestModel(providerquota.BatchGetQuotaRequest{}),
		swagger.WithResponseModel(providerquota.BatchGetQuotaResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.POST("/teams/catalog/provider-quota/:uuid/refresh", a.passthrough(tgQuotaRefresh, "uuid"), tags,
		swagger.WithDescription("Refresh one provider's quota from upstream"),
		swagger.WithResponseModel(quota.ProviderUsage{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/catalog/rule-flags", a.passthrough(tgRuleFlags), tags,
		swagger.WithDescription("The rule flag registry"),
		swagger.WithResponseModel(rule.FlagRegistryResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/catalog/mcp", a.passthrough(tgMCPConfig), tags,
		swagger.WithDescription("MCP runtime config (profiles a team can use)"),
		swagger.WithResponseModel(mcp.MCPRuntimeConfigResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
	g.GET("/teams/catalog/webtool", a.passthrough(tgWebTool), tags,
		swagger.WithDescription("Web Tool setup shared by every rule; keys are never returned"),
		swagger.WithResponseModel(mcp.WebToolSetupResponse{}),
		projects.WithRemoteClass(projects.RemotePlain))
}

// TeamHTTPLogs describes the borrowed access log response.
type TeamHTTPLogs struct {
	Total int              `json:"total"`
	Logs  []map[string]any `json:"logs"`
}
