package remotehosts

// The Team route table the gateway goes by (.design/team-remote-hosts.md G1).
// Every Team API route is listed with how a remote host's request on it is
// handled; TestRouteTableMatchesTeams fails when the root openapi.json gains a
// /api/v2/teams route that is not here (or loses one that is).
//
// routeRewrite: the answer carries Team ids (`team_id`, or a Team's own `id`
// on the routes in teamObjectRoutes) that get the host prefix. routePlain:
// nothing in the answer names a Team; it passes as it is.

var teamRoutes = map[string]routeClass{
	"GET /api/v2/teams":                                                     routeRewrite,
	"POST /api/v2/teams":                                                    routeRewrite,
	"PUT /api/v2/teams/{team_id}":                                           routeRewrite,
	"DELETE /api/v2/teams/{team_id}":                                        routePlain,
	"PUT /api/v2/teams/{team_id}/enable":                                    routeRewrite,
	"PUT /api/v2/teams/{team_id}/disable":                                   routeRewrite,
	"POST /api/v2/teams/{team_id}/duplicate":                                routeRewrite,
	"GET /api/v2/teams/{team_id}/rules":                                     routePlain,
	"POST /api/v2/teams/{team_id}/rules":                                    routePlain,
	"PUT /api/v2/teams/{team_id}/rules/{rule_id}":                           routePlain,
	"DELETE /api/v2/teams/{team_id}/rules/{rule_id}":                        routePlain,
	"POST /api/v2/teams/{team_id}/rules/reorder":                            routePlain,
	"GET /api/v2/teams/{team_id}/scenario":                                  routePlain,
	"PUT /api/v2/teams/{team_id}/scenario":                                  routePlain,
	"GET /api/v2/teams/{team_id}/flags":                                     routePlain,
	"GET /api/v2/teams/{team_id}/string-flags/{flag}":                       routePlain,
	"PUT /api/v2/teams/{team_id}/string-flags/{flag}":                       routePlain,
	"GET /api/v2/teams/keys":                                                routeRewrite,
	"GET /api/v2/teams/keys/limits":                                         routePlain,
	"GET /api/v2/teams/{team_id}/keys":                                      routeRewrite,
	"POST /api/v2/teams/{team_id}/keys":                                     routeRewrite,
	"DELETE /api/v2/teams/{team_id}/keys/{key_id}":                          routePlain,
	"PUT /api/v2/teams/{team_id}/keys/{key_id}/enable":                      routePlain,
	"PUT /api/v2/teams/{team_id}/keys/{key_id}/disable":                     routePlain,
	"PUT /api/v2/teams/{team_id}/keys/{key_id}/move":                        routeRewrite,
	"PUT /api/v2/teams/{team_id}/keys/{key_id}/permissions/{permission}":    routeRewrite,
	"DELETE /api/v2/teams/{team_id}/keys/{key_id}/permissions/{permission}": routeRewrite,
	"GET /api/v2/teams/{team_id}/keys/{key_id}/limits":                      routePlain,
	"PUT /api/v2/teams/{team_id}/keys/{key_id}/limits":                      routePlain,
	"GET /api/v2/teams/{team_id}/limits":                                    routePlain,
	"PUT /api/v2/teams/{team_id}/limits/{kind}":                             routePlain,
	"GET /api/v2/teams/limits/status":                                       routePlain,
	"GET /api/v2/teams/members/usage/stats":                                 routePlain,
	"GET /api/v2/teams/{team_id}/members/usage/stats":                       routePlain,
	"GET /api/v2/teams/{team_id}/members/usage/timeseries":                  routePlain,
	"GET /api/v2/teams/{team_id}/members/usage/performance":                 routePlain,
	"GET /api/v2/teams/{team_id}/members/usage/records":                     routeRewrite,
	"POST /api/v2/teams/{team_id}/keys/{key_id}/reveal":                     routePlain,
	"POST /api/v2/teams/{team_id}/keys/{key_id}/regenerate":                 routeRewrite,
	"GET /api/v2/teams/{team_id}/usage/records":                             routeRewrite,
	"GET /api/v2/teams/{team_id}/usage/activity":                            routePlain,
	"GET /api/v2/teams/{team_id}/http-logs":                                 routePlain,
	"GET /api/v2/teams/{team_id}/usage/stats":                               routePlain,
	"GET /api/v2/teams/{team_id}/requests":                                  routeRewrite,
	"GET /api/v2/teams/{team_id}/requests/{request_id}":                     routeRewrite,
	"GET /api/v2/teams/{team_id}/requests/{request_id}/trace":               routePlain,
	"GET /api/v2/teams/catalog/providers":                                   routePlain,
	"GET /api/v2/teams/catalog/providers/{uuid}":                            routePlain,
	"GET /api/v2/teams/catalog/providers/{uuid}/models":                     routePlain,
	"POST /api/v2/teams/catalog/providers/{uuid}/models":                    routePlain,
	"POST /api/v2/teams/catalog/provider-quota":                             routePlain,
	"POST /api/v2/teams/catalog/provider-quota/{uuid}/refresh":              routePlain,
	"GET /api/v2/teams/catalog/rule-flags":                                  routePlain,
	"GET /api/v2/teams/catalog/mcp":                                         routePlain,
	"GET /api/v2/teams/catalog/webtool":                                     routePlain,
}

// teamObjectRoutes answer Team objects, whose own `id` is a Team id.
var teamObjectRoutes = map[string]bool{
	"/api/v2/teams":                    true,
	"/api/v2/teams/:team_id":           true,
	"/api/v2/teams/:team_id/enable":    true,
	"/api/v2/teams/:team_id/disable":   true,
	"/api/v2/teams/:team_id/duplicate": true,
}
