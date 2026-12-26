package team

// Team's own API (.design/team-remote-hosts.md T1–T5): every call the Team
// pages make lives under /api/v2/teams, and every Team-scoped route names its
// Team in the path. A route resolves the Team, derives the routing scenario
// from it ("team" for the default Team, "team:<id>" otherwise), checks that
// the rule, key or request it names belongs to that Team, and then runs the
// existing handler of the borrowed route (rules, scenario flags, keys,
// limits, usage, request logs, the provider catalog) with the Team filled in.
// The client never sends a scenario, so one path segment says which Team
// (and, through the remote-hosts gateway, which machine) a request is for.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Router is the part of the engine the aliases need: its route list, to find
// the handler of the borrowed route they delegate to.
type Router interface {
	Routes() gin.RoutesInfo
}

// target is a borrowed route an alias delegates to.
type target struct{ method, path string }

// targets resolves borrowed routes to their handlers, once, on first use: by
// then every module is mounted. Schema generation never calls a route, so it
// never resolves anything.
type targets struct {
	router Router
	once   sync.Once
	byKey  map[target]gin.HandlerFunc
}

func (t *targets) handler(tg target) func(*gin.Context) {
	t.once.Do(func() {
		t.byKey = map[target]gin.HandlerFunc{}
		if t.router == nil {
			return
		}
		for _, r := range t.router.Routes() {
			t.byKey[target{r.Method, r.Path}] = r.HandlerFunc
		}
	})
	return t.byKey[tg]
}

// Borrowed routes the aliases run. TestAliasTargetsExist checks each against
// the root openapi.json, so removing or renaming one fails CI.
var (
	tgRules        = target{http.MethodGet, "/api/v1/rules"}
	tgRuleCreate   = target{http.MethodPost, "/api/v1/rule"}
	tgRuleUpdate   = target{http.MethodPost, "/api/v1/rule/:uuid"}
	tgRuleDelete   = target{http.MethodDelete, "/api/v1/rule/:uuid"}
	tgRuleReorder  = target{http.MethodPost, "/api/v1/rules/reorder"}
	tgRuleFlags    = target{http.MethodGet, "/api/v1/rule/flags/registry"}
	tgScenario     = target{http.MethodGet, "/api/v1/scenario/:scenario"}
	tgScenarioSet  = target{http.MethodPost, "/api/v1/scenario/:scenario"}
	tgFlags        = target{http.MethodGet, "/api/v1/scenario/:scenario/flags"}
	tgStringFlag   = target{http.MethodGet, "/api/v1/scenario/:scenario/string-flag/:flag"}
	tgStringSet    = target{http.MethodPut, "/api/v1/scenario/:scenario/string-flag/:flag"}
	tgKeys         = target{http.MethodGet, "/api/v1/tokens"}
	tgKeyCreate    = target{http.MethodPost, "/api/v1/tokens"}
	tgKeyDelete    = target{http.MethodDelete, "/api/v1/tokens/:token_id"}
	tgKeyEnable    = target{http.MethodPut, "/api/v1/tokens/:token_id/enable"}
	tgKeyDisable   = target{http.MethodPut, "/api/v1/tokens/:token_id/disable"}
	tgKeyMove      = target{http.MethodPut, "/api/v1/tokens/:token_id/team"}
	tgKeyGrant     = target{http.MethodPut, "/api/v1/tokens/:token_id/permissions/:permission"}
	tgKeyRevoke    = target{http.MethodDelete, "/api/v1/tokens/:token_id/permissions/:permission"}
	tgPolicies     = target{http.MethodGet, "/api/v1/limit-policies"}
	tgPolicySet    = target{http.MethodPut, "/api/v1/limit-policies/:kind/:ref"}
	tgLimitsStatus = target{http.MethodGet, "/api/v1/limits/status"}
	tgActivity     = target{http.MethodGet, "/api/v1/usage/team-activity"}
	tgHTTPLogs     = target{http.MethodGet, "/api/v1/system/logs"}
	tgUsageRecords = target{http.MethodGet, "/api/v1/usage/records"}
	tgUsageStats   = target{http.MethodGet, "/api/v1/usage/stats"}
	tgUsageSeries  = target{http.MethodGet, "/api/v1/usage/timeseries"}
	tgUsagePerf    = target{http.MethodGet, "/api/v1/usage/performance"}
	tgKeyRegen     = target{http.MethodPost, "/api/v1/tokens/:token_id/regenerate"}
	tgRequests     = target{http.MethodGet, "/api/v1/requests"}
	tgRequest      = target{http.MethodGet, "/api/v1/requests/:id"}
	tgTrace        = target{http.MethodGet, "/api/v1/traces/:trace_id"}
	tgProviders    = target{http.MethodGet, "/api/v2/providers"}
	tgProvider     = target{http.MethodGet, "/api/v2/providers/:uuid"}
	tgModels       = target{http.MethodGet, "/api/v2/provider-models/:uuid"}
	tgModelsFetch  = target{http.MethodPost, "/api/v2/provider-models/:uuid"}
	tgQuota        = target{http.MethodPost, "/api/v1/provider-quota/batch"}
	tgQuotaRefresh = target{http.MethodPost, "/api/v1/provider-quota/:uuid/refresh"}
	tgMCPConfig    = target{http.MethodGet, "/api/v1/mcp/config"}
	tgWebTool      = target{http.MethodGet, "/api/v1/webtool/setup"}
)

// allTargets lists every borrowed route (for the contract test).
var allTargets = []target{
	tgRules, tgRuleCreate, tgRuleUpdate, tgRuleDelete, tgRuleReorder, tgRuleFlags,
	tgScenario, tgScenarioSet, tgFlags, tgStringFlag, tgStringSet,
	tgKeys, tgKeyCreate, tgKeyDelete, tgKeyEnable, tgKeyDisable, tgKeyMove, tgKeyGrant, tgKeyRevoke, tgKeyRegen,
	tgPolicies, tgPolicySet, tgLimitsStatus,
	tgUsageRecords, tgUsageStats, tgUsageSeries, tgUsagePerf, tgActivity, tgHTTPLogs, tgRequests, tgRequest, tgTrace,
	tgProviders, tgProvider, tgModels, tgModelsFetch, tgQuota, tgQuotaRefresh, tgMCPConfig, tgWebTool,
}

// APIDeps is what the Team API needs besides the borrowed handlers.
type APIDeps struct {
	Teams  *db.TeamStore
	Tokens *db.APITokenStore
	Config *config.Config
	// Router finds the borrowed handlers (the gin engine).
	Router Router
	// Audit records a key reveal in the action log; nil records nothing.
	Audit func(action string, details map[string]any, success bool, message string)
	// Models of the request-log routes, which live in the server package
	// (it cannot be imported from here); used only for the spec.
	RequestListModel   any
	RequestDetailModel any
	TraceModel         any
}

// API serves /api/v2/teams.
type API struct {
	crud    *Handler
	tokens  *db.APITokenStore
	config  *config.Config
	targets *targets
	models  APIDeps
	// gateway, when set, runs before the Team routes: Remote's, which sends a
	// request naming a remote host's Team to that host
	// (.design/team-remote-hosts.md G1).
	gateway func(*swagger.RouteGroup) gin.HandlerFunc
}

// SetGateway puts a handler in front of the Team routes. Call it before the
// routes are registered; it is built for the Team group, which it reads each
// route's declared remote class from.
func (a *API) SetGateway(g func(*swagger.RouteGroup) gin.HandlerFunc) { a.gateway = g }

// NewAPI builds the Team API. Stores may be nil for schema generation.
func NewAPI(deps APIDeps) *API {
	return &API{
		crud:    NewHandler(deps.Teams, deps.Config),
		tokens:  deps.Tokens,
		config:  deps.Config,
		targets: &targets{router: deps.Router},
		models:  deps,
	}
}

// --- request shaping ---------------------------------------------------------

// run calls the borrowed route's handler on c as it now stands.
func (a *API) run(c *gin.Context, tg target) {
	h := a.targets.handler(tg)
	if h == nil {
		apierr.Message(c, http.StatusNotImplemented, "route unavailable on this server")
		return
	}
	h(c)
}

// setParams replaces the path parameters the borrowed handler reads.
func setParams(c *gin.Context, kv ...string) {
	params := gin.Params{}
	for i := 0; i+1 < len(kv); i += 2 {
		params = append(params, gin.Param{Key: kv[i], Value: kv[i+1]})
	}
	c.Params = params
}

// setQuery edits the query: each pair sets a value, an empty value deletes it.
// Keys the client may not choose (scenario, team_id) are always set here.
func setQuery(c *gin.Context, kv ...string) {
	q := c.Request.URL.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			q.Del(kv[i])
		} else {
			q.Set(kv[i], kv[i+1])
		}
	}
	c.Request.URL.RawQuery = q.Encode()
}

// setBodyFields overwrites top-level fields of the JSON body (an absent body
// is an empty object), so the client cannot name another scope.
func setBodyFields(c *gin.Context, fields map[string]any) bool {
	body := map[string]any{}
	if c.Request.Body != nil {
		raw, err := io.ReadAll(c.Request.Body)
		if err != nil {
			apierr.Message(c, http.StatusBadRequest, "unreadable body")
			return false
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				apierr.Message(c, http.StatusBadRequest, "body must be a JSON object")
				return false
			}
		}
	}
	for k, v := range fields {
		body[k] = v
	}
	raw, _ := json.Marshal(body)
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	c.Request.ContentLength = int64(len(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	return true
}

// captured is a borrowed handler's answer held back for a check.
type captured struct {
	gin.ResponseWriter
	status int
	header http.Header
	body   bytes.Buffer
}

func (w *captured) Header() http.Header         { return w.header }
func (w *captured) WriteHeader(code int)        { w.status = code }
func (w *captured) WriteHeaderNow()             {}
func (w *captured) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *captured) WriteString(s string) (int, error) {
	return w.body.WriteString(s)
}
func (w *captured) Status() int   { return w.status }
func (w *captured) Size() int     { return w.body.Len() }
func (w *captured) Written() bool { return w.body.Len() > 0 || w.status != 0 }

// capture runs tg on c and returns its answer without sending it.
func (a *API) capture(c *gin.Context, tg target) *captured {
	orig := c.Writer
	rec := &captured{ResponseWriter: orig, status: http.StatusOK, header: http.Header{}}
	c.Writer = rec
	a.run(c, tg)
	c.Writer = orig
	return rec
}

// replay sends a captured answer.
func (w *captured) replay(c *gin.Context) {
	for k, vs := range w.header {
		for _, v := range vs {
			c.Writer.Header().Add(k, v)
		}
	}
	c.Writer.WriteHeader(w.status)
	_, _ = c.Writer.Write(w.body.Bytes())
}

// --- scope -------------------------------------------------------------------

// team resolves :team_id, answering 404 when there is no such Team.
func (a *API) team(c *gin.Context) (*db.TeamRecord, bool) {
	if a.crud.store == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "teams unavailable")
		return nil, false
	}
	record, err := a.crud.store.Get(c.Param("team_id"))
	if err != nil {
		apierr.Message(c, http.StatusNotFound, "team not found")
		return nil, false
	}
	return record, true
}

// scenario is the routing scope of the Team in the path.
func (a *API) scenario(c *gin.Context) (string, bool) {
	record, ok := a.team(c)
	if !ok {
		return "", false
	}
	return string(db.TeamScenario(record.ID)), true
}

// ownRule checks that :rule_id is one of the Team's rules.
func (a *API) ownRule(c *gin.Context, scenario string) bool {
	if a.config == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "config unavailable")
		return false
	}
	rule := a.config.GetRuleByUUID(c.Param("rule_id"))
	if rule == nil || string(rule.GetScenario()) != scenario {
		apierr.Message(c, http.StatusNotFound, "rule not found in this team")
		return false
	}
	return true
}

// ownKey checks that :key_id is one of the Team's Sharing Keys. Keys are named
// by key_id, never by their string (.design/team.md §14).
func (a *API) ownKey(c *gin.Context, teamID string) (*db.APITokenRecord, bool) {
	if a.tokens == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "sharing keys unavailable")
		return nil, false
	}
	record, err := a.tokens.GetTokenByKeyID(c.Param("key_id"))
	if err != nil || record.TeamID != teamID {
		apierr.Message(c, http.StatusNotFound, "key not found in this team")
		return nil, false
	}
	return record, true
}

// teamKey resolves the Team and checks the key in one step.
func (a *API) teamKey(c *gin.Context) (*db.TeamRecord, *db.APITokenRecord, bool) {
	team, ok := a.team(c)
	if !ok {
		return nil, nil, false
	}
	key, ok := a.ownKey(c, team.ID)
	return team, key, ok
}

// --- rules ---------------------------------------------------------------------

func (a *API) listRules(c *gin.Context) {
	if s, ok := a.scenario(c); ok {
		setQuery(c, "scenario", s)
		a.run(c, tgRules)
	}
}

func (a *API) createRule(c *gin.Context) {
	if s, ok := a.scenario(c); ok && setBodyFields(c, map[string]any{"scenario": s}) {
		a.run(c, tgRuleCreate)
	}
}

func (a *API) updateRule(c *gin.Context) {
	s, ok := a.scenario(c)
	if !ok || !a.ownRule(c, s) || !setBodyFields(c, map[string]any{"scenario": s}) {
		return
	}
	setParams(c, "uuid", c.Param("rule_id"))
	a.run(c, tgRuleUpdate)
}

func (a *API) deleteRule(c *gin.Context) {
	s, ok := a.scenario(c)
	if !ok || !a.ownRule(c, s) {
		return
	}
	setParams(c, "uuid", c.Param("rule_id"))
	a.run(c, tgRuleDelete)
}

func (a *API) reorderRules(c *gin.Context) {
	if s, ok := a.scenario(c); ok && setBodyFields(c, map[string]any{"scenario": s}) {
		a.run(c, tgRuleReorder)
	}
}

// --- scenario settings ---------------------------------------------------------

func (a *API) withScenario(tg target) func(*gin.Context) {
	return func(c *gin.Context) {
		s, ok := a.scenario(c)
		if !ok {
			return
		}
		flag := c.Param("flag")
		setParams(c, "scenario", s, "flag", flag)
		a.run(c, tg)
	}
}

func (a *API) setScenarioConfig(c *gin.Context) {
	s, ok := a.scenario(c)
	if !ok || !setBodyFields(c, map[string]any{"scenario": s}) {
		return
	}
	setParams(c, "scenario", s)
	a.run(c, tgScenarioSet)
}

// --- keys ------------------------------------------------------------------------

func (a *API) listAllKeys(c *gin.Context) {
	setQuery(c, "team_id", "", "user_id", "")
	a.run(c, tgKeys)
}

func (a *API) listKeys(c *gin.Context) {
	if team, ok := a.team(c); ok {
		setQuery(c, "team_id", team.ID, "user_id", "")
		a.run(c, tgKeys)
	}
}

func (a *API) createKey(c *gin.Context) {
	if team, ok := a.team(c); ok && setBodyFields(c, map[string]any{"team_id": team.ID}) {
		a.run(c, tgKeyCreate)
	}
}

// onKey runs tg on one of the Team's keys.
func (a *API) onKey(tg target) func(*gin.Context) {
	return func(c *gin.Context) {
		if _, key, ok := a.teamKey(c); ok {
			setParams(c, "token_id", key.TokenID, "permission", c.Param("permission"))
			a.run(c, tg)
		}
	}
}

// KeyRevealResponse carries one key string.
type KeyRevealResponse struct {
	Token string `json:"token"`
}

// revealKey answers one of the Team's key strings and records that it did
// (the action log holds the Team and key, never the value).
func (a *API) revealKey(c *gin.Context) {
	team, key, ok := a.teamKey(c)
	if !ok {
		return
	}
	if key.RevokedAt != nil {
		a.audit(c, team.ID, false, "revoked")
		apierr.Message(c, http.StatusBadRequest, "a revoked key cannot be revealed")
		return
	}
	a.audit(c, team.ID, true, "")
	c.JSON(http.StatusOK, KeyRevealResponse{Token: key.TokenID})
}

func (a *API) audit(c *gin.Context, teamID string, success bool, message string) {
	if a.models.Audit == nil {
		return
	}
	a.models.Audit("sharing_key_reveal", map[string]any{
		"team_id": teamID, "key_id": c.Param("key_id"), "client_ip": c.ClientIP(), "user_agent": c.Request.UserAgent(),
	}, success, message)
}

// --- limits ----------------------------------------------------------------------

var teamLimitKinds = map[string]bool{"team": true, "team_member": true}

func (a *API) listTeamLimits(c *gin.Context) {
	team, ok := a.team(c)
	if !ok {
		return
	}
	kind := c.Query("kind")
	if !teamLimitKinds[kind] {
		apierr.Message(c, http.StatusBadRequest, "kind must be team or team_member")
		return
	}
	setQuery(c, "kind", kind, "ref", team.ID)
	a.run(c, tgPolicies)
}

func (a *API) setTeamLimit(c *gin.Context) {
	team, ok := a.team(c)
	if !ok {
		return
	}
	kind := c.Param("kind")
	if !teamLimitKinds[kind] {
		apierr.Message(c, http.StatusBadRequest, "kind must be team or team_member")
		return
	}
	setParams(c, "kind", kind, "ref", team.ID)
	a.run(c, tgPolicySet)
}

func (a *API) listKeyLimits(c *gin.Context) {
	setQuery(c, "kind", "user", "ref", "")
	a.run(c, tgPolicies)
}

func (a *API) getKeyLimit(c *gin.Context) {
	if _, key, ok := a.teamKey(c); ok {
		setQuery(c, "kind", "user", "ref", key.UserID)
		a.run(c, tgPolicies)
	}
}

func (a *API) setKeyLimit(c *gin.Context) {
	if _, key, ok := a.teamKey(c); ok {
		setParams(c, "kind", "user", "ref", key.UserID)
		a.run(c, tgPolicySet)
	}
}

// --- usage and logs --------------------------------------------------------------

// inScope selects the team recorded on the request. Routing scenarios
// (team:<id>) are not the public scenario logged on /tingly/team.
func (a *API) inScope(tg target) func(*gin.Context) {
	return func(c *gin.Context) {
		if team, ok := a.team(c); ok {
			setQuery(c, "scenario", "", "team_id", team.ID)
			a.run(c, tg)
		}
	}
}

// memberGroupBys are the groupings of member usage (T6).
var memberGroupBys = map[string]bool{"team_user": true, "user": true, "model": true, "provider": true}

// members runs tg on the usage recorded under the Team in the path (every
// Team's when the path names none): what its keys used, whatever rules served
// it (.design/team-remote-hosts.md T6). Only the stats route groups.
func (a *API) members(tg target) func(*gin.Context) {
	return func(c *gin.Context) {
		teamID := ""
		if c.Param("team_id") != "" {
			team, ok := a.team(c)
			if !ok {
				return
			}
			teamID = team.ID
		}
		if tg == tgUsageStats && !memberGroupBys[c.Request.URL.Query().Get("group_by")] {
			apierr.Message(c, http.StatusBadRequest, "group_by must be team_user, user, model or provider")
			return
		}
		setQuery(c, "team_id", teamID)
		a.run(c, tg)
	}
}

// teamRequest reads a request record and checks it was the Team's.
func (a *API) teamRequest(c *gin.Context) (*captured, string, bool) {
	team, ok := a.team(c)
	if !ok {
		return nil, "", false
	}
	setQuery(c, "scenario", "", "team_id", team.ID)
	setParams(c, "id", c.Param("request_id"))
	rec := a.capture(c, tgRequest)
	if rec.status != http.StatusOK {
		rec.replay(c)
		return nil, "", false
	}
	var detail struct {
		TeamID  string `json:"team_id"`
		TraceID string `json:"trace_id"`
	}
	if json.Unmarshal(rec.body.Bytes(), &detail) != nil || detail.TeamID != team.ID {
		apierr.Message(c, http.StatusNotFound, "request not found in this team")
		return nil, "", false
	}
	return rec, detail.TraceID, true
}

func (a *API) getRequest(c *gin.Context) {
	if rec, _, ok := a.teamRequest(c); ok {
		rec.replay(c)
	}
}

func (a *API) getTrace(c *gin.Context) {
	_, traceID, ok := a.teamRequest(c)
	if !ok {
		return
	}
	if traceID == "" {
		apierr.Message(c, http.StatusNotFound, "request has no trace")
		return
	}
	setParams(c, "trace_id", traceID)
	a.run(c, tgTrace)
}

// --- catalog ---------------------------------------------------------------------

// passthrough runs tg with the given path parameters carried over.
func (a *API) passthrough(tg target, params ...string) func(*gin.Context) {
	return func(c *gin.Context) {
		kv := make([]string, 0, 2*len(params))
		for _, p := range params {
			kv = append(kv, p, c.Param(p))
		}
		setParams(c, kv...)
		a.run(c, tg)
	}
}
