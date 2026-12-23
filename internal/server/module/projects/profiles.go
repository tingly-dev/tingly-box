package projects

// Profile aliases (.design/remote-hosts.md D15): the Claude Code profiles and
// model tiers the Projects pickers offer, and the route a session's quota ring
// reads, under /api/v1/projects. Each alias fixes the scenario to claude_code
// and runs the handler of the scenario route it stands for, found in the
// engine's route list, so no profile logic lives here. Being on Projects'
// group puts them behind Projects' gate and the remote-hosts gateway: with
// `?host=` a remote project's picker reads that machine's profiles.

import (
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Router finds the handlers the aliases run (the gin engine).
type Router interface {
	Routes() gin.RoutesInfo
}

// borrowed is a scenario route an alias runs: "METHOD /full/path".
type borrowed struct{ method, path string }

// The scenario routes behind the aliases. TestProfileAliasTargetsExist checks
// them against the root openapi.json.
var (
	borrowedProfiles = borrowed{http.MethodGet, "/api/v1/scenario/:scenario/profiles"}
	borrowedModels   = borrowed{http.MethodGet, "/api/v1/scenario/:scenario/models"}
	borrowedRoute    = borrowed{http.MethodGet, "/api/v1/scenario/:scenario/route"}
)

// profileAliases resolves the borrowed handlers once, on first use, when
// every module is mounted. Schema generation never calls a route.
type profileAliases struct {
	router Router
	once   sync.Once
	byKey  map[borrowed]gin.HandlerFunc
}

func (a *profileAliases) handler(b borrowed) gin.HandlerFunc {
	a.once.Do(func() {
		a.byKey = map[borrowed]gin.HandlerFunc{}
		if a.router == nil {
			return
		}
		for _, r := range a.router.Routes() {
			a.byKey[borrowed{r.Method, r.Path}] = r.HandlerFunc
		}
	})
	return a.byKey[b]
}

// run calls b's handler on c with the scenario set to claude_code; the
// query (profile, tier, model) passes as the client sent it.
func (a *profileAliases) run(b borrowed) swagger.Handler {
	return func(c *gin.Context) {
		h := a.handler(b)
		if h == nil {
			apierr.Message(c, http.StatusNotImplemented, "profiles are unavailable on this server")
			return
		}
		c.Params = gin.Params{{Key: "scenario", Value: string(typ.ScenarioClaudeCode)}}
		h(c)
	}
}

// LaunchProfilesResponse is the Claude Code profiles a launch picker offers.
type LaunchProfilesResponse struct {
	Success bool              `json:"success"`
	Data    []typ.ProfileMeta `json:"data"`
}

const hostQueryDoc = "Remote host id: the remote-hosts gateway answers from that machine (.design/remote-hosts.md D14); absent for this one"

func (h *Handler) registerProfileAliases(group *swagger.RouteGroup) {
	a := &profileAliases{router: h.router}
	tag := swagger.WithTags("projects")
	group.GET("/projects/profiles", a.run(borrowedProfiles), tag,
		swagger.WithDescription("The Claude Code profiles a project, thread or folder session can launch with (alias of GET /scenario/claude_code/profiles)"),
		swagger.WithQuery("host", "string", hostQueryDoc),
		swagger.WithResponseModel(LaunchProfilesResponse{}),
	)
	group.GET("/projects/profiles/models", a.run(borrowedModels), tag,
		swagger.WithDescription("The model tiers Claude Code can be asked for under the main routing or a profile, each with its current route (alias of GET /scenario/claude_code/models)"),
		swagger.WithQuery("profile", "string", "Claude Code profile id; empty is the main claude_code routing"),
		swagger.WithQuery("host", "string", hostQueryDoc),
		swagger.WithResponseModel(scenario.ClaudeCodeModelsResponse{}),
	)
	group.GET("/projects/profiles/route", a.run(borrowedRoute), tag,
		swagger.WithDescription("Where a session's next request is routed under a profile and tier, and the quota it draws on (alias of GET /scenario/claude_code/route)"),
		swagger.WithQuery("profile", "string", "Claude Code profile id; empty is the main claude_code routing"),
		swagger.WithQuery("tier", "string", "Model tier alias the session asks for; empty is the default tier"),
		swagger.WithQuery("model", "string", "Model the latest turn asked for, used when the tier cannot be read"),
		swagger.WithQuery("host", "string", hostQueryDoc),
		swagger.WithResponseModel(scenario.ClaudeCodeRouteResponse{}),
	)
}
