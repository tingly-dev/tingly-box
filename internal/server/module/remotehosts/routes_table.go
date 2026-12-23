package remotehosts

// The Projects route table the gateway goes by
// (.design/remote-hosts.md D14). Every Projects route is listed with how a
// remote host's request on it is handled; TestRouteTableMatchesProjects fails
// when Projects gains a route that is not here (or loses one that is).

// routeClass is what the gateway does with a route for a remote host.
type routeClass int

const (
	// routeRewrite: forwarded, ids stripped on the way and prefixed on the answer.
	routeRewrite routeClass = iota + 1
	// routePlain: forwarded; the answer carries no entity ids and passes as is.
	routePlain
	// routeLocal: this box's only (IM bindings, Chats, settings); never forwarded.
	routeLocal
)

var projectsRoutes = map[string]routeClass{
	"GET /api/v1/projects/bookmarks":                                    routeRewrite,
	"PUT /api/v1/projects/threads/{id}/bookmarks/{target}":              routeRewrite,
	"DELETE /api/v1/projects/threads/{id}/bookmarks/{target}":           routeRewrite,
	"GET /api/v1/conversations":                                         routeLocal,
	"POST /api/v1/conversations":                                        routeLocal,
	"DELETE /api/v1/conversations/{id}":                                 routeLocal,
	"GET /api/v1/conversations/{id}":                                    routeLocal,
	"PATCH /api/v1/conversations/{id}":                                  routeLocal,
	"POST /api/v1/conversations/{id}/messages":                          routeLocal,
	"POST /api/v1/conversations/{id}/regenerate":                        routeLocal,
	"GET /api/v1/health":                                                routeLocal,
	"GET /api/v1/models":                                                routeLocal,
	"GET /api/v1/projects":                                              routeRewrite,
	"POST /api/v1/projects":                                             routeRewrite,
	"GET /api/v1/projects/channel-bindings":                             routeLocal,
	"PUT /api/v1/projects/channel-bindings":                             routeLocal,
	"DELETE /api/v1/projects/channel-bindings/{id}":                     routeLocal,
	"DELETE /api/v1/projects/defaults":                                  routePlain,
	"GET /api/v1/projects/defaults":                                     routePlain,
	"PATCH /api/v1/projects/defaults":                                   routePlain,
	"GET /api/v1/projects/defaults/coordinator-prompt":                  routePlain,
	"PUT /api/v1/projects/defaults/coordinator-prompt":                  routePlain,
	"GET /api/v1/projects/defaults/output-style":                        routePlain,
	"PUT /api/v1/projects/defaults/output-style":                        routePlain,
	"GET /api/v1/projects/deleted":                                      routeRewrite,
	"POST /api/v1/projects/directories":                                 routePlain,
	"POST /api/v1/projects/directories/create":                          routePlain,
	"POST /api/v1/projects/directories/inspect":                         routePlain,
	"GET /api/v1/projects/events":                                       routeRewrite,
	"GET /api/v1/projects/models":                                       routePlain,
	"POST /api/v1/projects/repos/inspect":                               routePlain,
	"GET /api/v1/projects/runtime":                                      routePlain,
	"GET /api/v1/projects/threads":                                      routeRewrite,
	"GET /api/v1/projects/threads/permission-modes":                     routePlain,
	"DELETE /api/v1/projects/threads/{id}":                              routeRewrite,
	"GET /api/v1/projects/threads/{id}":                                 routeRewrite,
	"POST /api/v1/projects/threads/{id}/archive":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/attachments":                    routeRewrite,
	"GET /api/v1/projects/threads/{id}/attachments/file":                routeRewrite,
	"PUT /api/v1/projects/threads/{id}/auto-answer":                     routeRewrite,
	"POST /api/v1/projects/threads/{id}/btw":                            routeRewrite,
	"GET /api/v1/projects/threads/{id}/cleanup":                         routeRewrite,
	"GET /api/v1/projects/threads/{id}/commands":                        routeRewrite,
	"PUT /api/v1/projects/threads/{id}/commands":                        routeRewrite,
	"GET /api/v1/projects/threads/{id}/decisions":                       routeRewrite,
	"POST /api/v1/projects/threads/{id}/decisions/dismiss":              routeRewrite,
	"PUT /api/v1/projects/threads/{id}/effort":                          routeRewrite,
	"GET /api/v1/projects/threads/{id}/events":                          routeRewrite,
	"POST /api/v1/projects/threads/{id}/events/{eid}/action":            routeRewrite,
	"POST /api/v1/projects/threads/{id}/events/{eid}/choose":            routeRewrite,
	"POST /api/v1/projects/threads/{id}/events/{eid}/start":             routeRewrite,
	"GET /api/v1/projects/threads/{id}/files":                           routeRewrite,
	"POST /api/v1/projects/threads/{id}/fork":                           routeRewrite,
	"POST /api/v1/projects/threads/{id}/handoff":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/links/refresh":                  routeRewrite,
	"POST /api/v1/projects/threads/{id}/merge":                          routeRewrite,
	"GET /api/v1/projects/threads/{id}/merge/draft":                     routeRewrite,
	"POST /api/v1/projects/threads/{id}/messages":                       routeRewrite,
	"PUT /api/v1/projects/threads/{id}/model":                           routeRewrite,
	"PUT /api/v1/projects/threads/{id}/permission-mode":                 routeRewrite,
	"PUT /api/v1/projects/threads/{id}/profile":                         routeRewrite,
	"GET /api/v1/projects/threads/{id}/prs/{number}/diff":               routeRewrite,
	"GET /api/v1/projects/threads/{id}/prs/{number}/diff/file":          routeRewrite,
	"POST /api/v1/projects/threads/{id}/prs/{number}/resolve-conflicts": routeRewrite,
	"DELETE /api/v1/projects/threads/{id}/queue":                        routeRewrite,
	"DELETE /api/v1/projects/threads/{id}/queue/{qid}":                  routeRewrite,
	"POST /api/v1/projects/threads/{id}/queue/{qid}/insert":             routeRewrite,
	"POST /api/v1/projects/threads/{id}/queue/{qid}/interrupt":          routeRewrite,
	"POST /api/v1/projects/threads/{id}/reopen":                         routeRewrite,
	"GET /api/v1/projects/threads/{id}/requests":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/resolve":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/respond":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/restart":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/restore":                        routeRewrite,
	"POST /api/v1/projects/threads/{id}/retry":                          routeRewrite,
	"POST /api/v1/projects/threads/{id}/stop":                           routeRewrite,
	"GET /api/v1/projects/threads/{id}/subagents":                       routeRewrite,
	"GET /api/v1/projects/threads/{id}/tasks/{task_id}/output":          routeRewrite,
	"POST /api/v1/projects/threads/{id}/tasks/{task_id}/stop":           routeRewrite,
	"PUT /api/v1/projects/threads/{id}/title":                           routeRewrite,
	"DELETE /api/v1/projects/{id}":                                      routeRewrite,
	"GET /api/v1/projects/{id}":                                         routeRewrite,
	"PATCH /api/v1/projects/{id}":                                       routeRewrite,
	"POST /api/v1/projects/{id}/attachments":                            routeRewrite,
	"GET /api/v1/projects/{id}/coordinator-prompt":                      routeRewrite,
	"PUT /api/v1/projects/{id}/coordinator-prompt":                      routeRewrite,
	"POST /api/v1/projects/{id}/coordinator/queue/{eid}/insert":         routeRewrite,
	"POST /api/v1/projects/{id}/coordinator/queue/{eid}/interrupt":      routeRewrite,
	"POST /api/v1/projects/{id}/coordinator/recover":                    routeRewrite,
	"POST /api/v1/projects/{id}/coordinator/restart":                    routeRewrite,
	"POST /api/v1/projects/{id}/coordinator/stop":                       routeRewrite,
	"POST /api/v1/projects/{id}/directories/remotes":                    routeRewrite,
	"GET /api/v1/projects/{id}/dirs/file":                               routeRewrite,
	"GET /api/v1/projects/{id}/dirs/tree":                               routeRewrite,
	"GET /api/v1/projects/{id}/events":                                  routeRewrite,
	"GET /api/v1/projects/{id}/files":                                   routeRewrite,
	"GET /api/v1/projects/{id}/fork":                                    routeRewrite,
	"POST /api/v1/projects/{id}/fork":                                   routeRewrite,
	"GET /api/v1/projects/{id}/leftovers":                               routeRewrite,
	"GET /api/v1/projects/{id}/library":                                 routeRewrite,
	"POST /api/v1/projects/{id}/library":                                routeRewrite,
	"GET /api/v1/projects/{id}/library/archive":                         routeRewrite,
	"GET /api/v1/projects/{id}/library/copy":                            routeRewrite,
	"DELETE /api/v1/projects/{id}/library/file":                         routeRewrite,
	"GET /api/v1/projects/{id}/library/file":                            routeRewrite,
	"DELETE /api/v1/projects/{id}/library/folder":                       routeRewrite,
	"GET /api/v1/projects/{id}/library/folder":                          routeRewrite,
	"GET /api/v1/projects/{id}/library/search":                          routeRewrite,
	"GET /api/v1/projects/{id}/library/tree":                            routeRewrite,
	"POST /api/v1/projects/{id}/links/refresh":                          routeRewrite,
	"GET /api/v1/projects/{id}/local-sessions":                          routeRewrite,
	"POST /api/v1/projects/{id}/local-sessions":                         routeRewrite,
	"GET /api/v1/projects/{id}/memory":                                  routeRewrite,
	"DELETE /api/v1/projects/{id}/memory/{name}":                        routeRewrite,
	"GET /api/v1/projects/{id}/memory/{name}":                           routeRewrite,
	"PUT /api/v1/projects/{id}/memory/{name}":                           routeRewrite,
	"GET /api/v1/projects/{id}/output-style":                            routePlain,
	"PUT /api/v1/projects/{id}/output-style":                            routePlain,
	"GET /api/v1/projects/{id}/requests":                                routeRewrite,
	"POST /api/v1/projects/{id}/restore":                                routeRewrite,
	"GET /api/v1/projects/{id}/schedules":                               routeRewrite,
	"POST /api/v1/projects/{id}/schedules":                              routeRewrite,
	"POST /api/v1/projects/{id}/schedules/preview":                      routeRewrite,
	"DELETE /api/v1/projects/{id}/schedules/{scheduleId}":               routeRewrite,
	"PATCH /api/v1/projects/{id}/schedules/{scheduleId}":                routeRewrite,
	"POST /api/v1/projects/{id}/schedules/{scheduleId}/run":             routeRewrite,
	"GET /api/v1/projects/{id}/skill-sources":                           routeRewrite,
	"GET /api/v1/projects/{id}/thread-model-reset":                      routePlain,
	"POST /api/v1/projects/{id}/thread-model-reset":                     routePlain,
	"GET /api/v1/projects/{id}/threads":                                 routeRewrite,
	"POST /api/v1/projects/{id}/threads":                                routeRewrite,
	"GET /api/v1/projects/{id}/usage":                                   routeRewrite,
	"GET /api/v1/settings":                                              routeLocal,
	"PUT /api/v1/settings":                                              routeLocal,
	"POST /api/v1/settings/models":                                      routeLocal,
	"POST /api/v1/settings/test":                                        routeLocal,
}

// hostProjectsRoutes are the routes Tingly Box itself adds to Projects' group
// (internal/server/module/projects), so they are in the root openapi.json but
// not in Projects' own. TestHostRouteTableMatchesRootSpec fails when the host
// adds one that is not classified here.
var hostProjectsRoutes = map[string]routeClass{
	// A signed link is good on the box that signed it only.
	"POST /api/v1/projects/download-links": routeLocal,
	// The profile aliases (.design/remote-hosts.md D15): a remote project's
	// launch picker and quota ring read that host's profiles. Profile ids
	// are names on that machine, not entity ids, so the answer passes as is.
	"GET /api/v1/projects/profiles":        routePlain,
	"GET /api/v1/projects/profiles/models": routePlain,
	"GET /api/v1/projects/profiles/route":  routePlain,
}

// classOf is how the gateway treats a route ("METHOD /path/{param}") for a
// remote host; 0 for one in neither table.
func classOf(key string) routeClass {
	if c, ok := projectsRoutes[key]; ok {
		return c
	}
	return hostProjectsRoutes[key]
}
