package team

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/rule"
	"github.com/tingly-dev/tingly-box/internal/server/module/sharing"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/swagger"
)

// echo answers what a borrowed handler was given: its path parameters, query
// and body. Stands in for the borrowed routes whose own tests live elsewhere.
func echo(c *gin.Context) {
	params := map[string]string{}
	for _, p := range c.Params {
		params[p.Key] = p.Value
	}
	body, _ := io.ReadAll(c.Request.Body)
	c.JSON(http.StatusOK, gin.H{"params": params, "query": c.Request.URL.Query(), "body": string(body)})
}

type echoed struct {
	Params map[string]string   `json:"params"`
	Query  map[string][]string `json:"query"`
	Body   string              `json:"body"`
}

type apiFixture struct {
	api    *API
	router *gin.Engine
	cfg    *config.Config
	tokens *db.APITokenStore
	team   string // a non-default Team's id
}

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	sm := cfg.StoreManager()
	router := gin.New()

	// Real handlers for the routes whose scope checks matter most.
	rules := rule.NewHandler(cfg)
	router.GET("/api/v1/rules", rules.GetRules)
	router.POST("/api/v1/rule", rules.CreateRule)
	router.POST("/api/v1/rule/:uuid", rules.UpdateRule)
	router.DELETE("/api/v1/rule/:uuid", rules.DeleteRule)
	router.POST("/api/v1/rules/reorder", rules.ReorderRules)
	keys := sharing.NewHandler(sm.APIToken())
	router.GET("/api/v1/tokens", keys.List)
	router.POST("/api/v1/tokens", keys.Create)
	router.DELETE("/api/v1/tokens/:token_id", keys.Delete)
	router.PUT("/api/v1/tokens/:token_id/enable", keys.Enable)
	router.PUT("/api/v1/tokens/:token_id/team", keys.MoveToTeam)

	// The rest echo what they were given.
	for _, tg := range []target{tgScenario, tgScenarioSet, tgFlags, tgStringSet, tgUsageStats,
		tgUsageSeries, tgUsagePerf, tgUsageRecords, tgHTTPLogs, tgActivity, tgKeyRegen, tgRequests, tgTrace, tgPolicies, tgPolicySet, tgProvider} {
		router.Handle(tg.method, tg.path, echo)
	}
	// Request records: "mine" is the fixture Team's, anything else another scope's.
	f := &apiFixture{router: router, cfg: cfg, tokens: sm.APIToken()}
	router.GET("/api/v1/requests/:id", func(c *gin.Context) {
		teamID := "other"
		if c.Param("id") == "mine" {
			teamID = f.team
		}
		if c.Query("team_id") != f.team {
			c.AbortWithStatus(400)
			return
		}
		c.JSON(http.StatusOK, gin.H{"request_id": c.Param("id"), "scenario": "team", "team_id": teamID, "trace_id": "tr-" + c.Param("id")})
	})

	api := NewAPI(APIDeps{Teams: sm.Team(), Tokens: sm.APIToken(), Config: cfg, Router: router})
	api.RegisterRoutes(&module.Routes{Manager: swagger.NewRouteManager(router)})

	created := performRequest(router, http.MethodPost, "/api/v2/teams", `{"name":"Research"}`)
	var info TeamInfo
	if err := json.Unmarshal(created.Body.Bytes(), &info); err != nil || created.Code != http.StatusCreated {
		t.Fatalf("create team: %d %s", created.Code, created.Body.String())
	}
	f.team = info.ID
	f.api = api
	return f
}

func (f *apiFixture) do(t *testing.T, method, path, body string) (int, []byte) {
	t.Helper()
	rec := performRequest(f.router, method, path, body)
	return rec.Code, rec.Body.Bytes()
}

func (f *apiFixture) echo(t *testing.T, method, path, body string) echoed {
	t.Helper()
	code, raw := f.do(t, method, path, body)
	if code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, path, code, raw)
	}
	var e echoed
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAPI_RulesStayInTheTeamScope(t *testing.T) {
	f := newAPIFixture(t)
	scope := db.TeamScenario(f.team)
	base := "/api/v2/teams/" + f.team + "/rules"

	// A body naming another scenario still lands in the Team's.
	code, raw := f.do(t, http.MethodPost, base, `{"scenario":"openai","request_model":"m1","active":true}`)
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("create rule = %d: %s", code, raw)
	}
	var own typ.Rule
	for _, r := range f.cfg.GetRequestConfigs() {
		if r.RequestModel == "m1" {
			own = r
		}
	}
	if own.Scenario != scope {
		t.Fatalf("rule scenario = %q, want %q", own.Scenario, scope)
	}

	// Another scope's rule is not this Team's to read, change or delete.
	if err := f.cfg.AddRule(typ.Rule{Scenario: typ.ScenarioOpenAI, RequestModel: "other", Active: true}); err != nil {
		t.Fatal(err)
	}
	var other typ.Rule
	for _, r := range f.cfg.GetRequestConfigs() {
		if r.RequestModel == "other" {
			other = r
		}
	}
	if code, _ := f.do(t, http.MethodPut, base+"/"+other.UUID, `{"request_model":"x"}`); code != http.StatusNotFound {
		t.Fatalf("update other scope's rule = %d, want 404", code)
	}
	if code, _ := f.do(t, http.MethodDelete, base+"/"+other.UUID, ""); code != http.StatusNotFound {
		t.Fatalf("delete other scope's rule = %d, want 404", code)
	}

	// The list holds only the Team's rule.
	code, raw = f.do(t, http.MethodGet, base, "")
	if code != http.StatusOK || !strings.Contains(string(raw), own.UUID) || strings.Contains(string(raw), other.UUID) {
		t.Fatalf("list = %d: %s", code, raw)
	}

	// Updating its own rule keeps the scope even if the body names another.
	body := `{"uuid":"` + own.UUID + `","scenario":"openai","request_model":"m2","active":true}`
	if code, raw := f.do(t, http.MethodPut, base+"/"+own.UUID, body); code != http.StatusOK {
		t.Fatalf("update own rule = %d: %s", code, raw)
	}
	if r := f.cfg.GetRuleByUUID(own.UUID); r == nil || r.Scenario != scope || r.RequestModel != "m2" {
		t.Fatalf("updated rule = %+v", r)
	}
	if code, raw := f.do(t, http.MethodDelete, base+"/"+own.UUID, ""); code != http.StatusOK {
		t.Fatalf("delete own rule = %d: %s", code, raw)
	}
}

func TestAPI_KeysBelongToTheirTeam(t *testing.T) {
	f := newAPIFixture(t)
	base := "/api/v2/teams/" + f.team + "/keys"

	code, raw := f.do(t, http.MethodPost, base, `{"display_name":"alice","team_id":"`+db.DefaultTeamID+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("create key = %d: %s", code, raw)
	}
	var created sharing.TokenCreateResponse
	_ = json.Unmarshal(raw, &created)
	if created.TeamID != f.team || !strings.HasPrefix(created.Token, "tb-share-") {
		t.Fatalf("created = %+v", created)
	}
	foreign, err := f.tokens.CreateTokenForTeam("u-bob", "tb-share-bob", db.DefaultTeamID, "bob", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}

	// The Team's list has its key only; the all-Teams list has both.
	_, raw = f.do(t, http.MethodGet, base, "")
	if !strings.Contains(string(raw), `"key_id":"`+created.KeyID+`"`) || strings.Contains(string(raw), `"key_id":"`+sharing.KeyID(foreign)+`"`) || strings.Contains(string(raw), created.Token) {
		t.Fatalf("team keys: %s", raw)
	}
	_, raw = f.do(t, http.MethodGet, "/api/v2/teams/keys?team_id="+f.team, "")
	if !strings.Contains(string(raw), `"key_id":"`+created.KeyID+`"`) || !strings.Contains(string(raw), `"key_id":"`+sharing.KeyID(foreign)+`"`) || strings.Contains(string(raw), foreign.TokenID) {
		t.Fatalf("all keys: %s", raw)
	}

	// Another Team's key is refused; its own key works.
	if code, _ := f.do(t, http.MethodDelete, base+"/"+sharing.KeyID(foreign), ""); code != http.StatusNotFound {
		t.Fatalf("delete foreign key = %d, want 404", code)
	}
	if code, raw := f.do(t, http.MethodPut, base+"/"+created.KeyID+"/enable", ""); code != http.StatusNoContent {
		t.Fatalf("enable own key = %d: %s", code, raw)
	}
	if code, raw := f.do(t, http.MethodPut, base+"/"+created.KeyID+"/move", `{"team_id":"`+db.DefaultTeamID+`"}`); code != http.StatusOK {
		t.Fatalf("move own key = %d: %s", code, raw)
	}
	if code, _ := f.do(t, http.MethodDelete, base+"/"+created.KeyID, ""); code != http.StatusNotFound {
		t.Fatalf("a moved key is no longer this team's: %d", code)
	}
}

func TestAPI_ScopeComesFromThePath(t *testing.T) {
	f := newAPIFixture(t)
	scope := string(db.TeamScenario(f.team))
	team := "/api/v2/teams/" + f.team

	e := f.echo(t, http.MethodPut, team+"/scenario", `{"scenario":"openai","extensions":{"a":1}}`)
	if e.Params["scenario"] != scope || !strings.Contains(e.Body, `"scenario":"`+scope+`"`) || !strings.Contains(e.Body, `"extensions"`) {
		t.Fatalf("scenario set: %+v", e)
	}
	e = f.echo(t, http.MethodPut, team+"/string-flags/web_tool", `{"value":"x"}`)
	if e.Params["scenario"] != scope || e.Params["flag"] != "web_tool" {
		t.Fatalf("string flag: %+v", e)
	}
	for _, path := range []string{"/usage/activity", "/http-logs"} {
		e = f.echo(t, http.MethodGet, team+path+"?scenario=team&team_id=x", "")
		if got := e.Query["team_id"]; len(got) != 1 || got[0] != f.team || e.Query["scenario"] != nil {
			t.Fatalf("%s scope: %+v", path, e.Query)
		}
	}
	e = f.echo(t, http.MethodGet, team+"/usage/stats?group_by=model&scenario=openai&team_id=x", "")
	if got := e.Query["team_id"]; len(got) != 1 || got[0] != f.team || e.Query["scenario"] != nil || e.Query["group_by"][0] != "model" {
		t.Fatalf("usage query: %+v", e.Query)
	}
	e = f.echo(t, http.MethodGet, "/api/v2/teams/"+db.DefaultTeamID+"/requests?limit=5", "")
	if got := e.Query["team_id"]; len(got) != 1 || got[0] != db.DefaultTeamID || e.Query["scenario"] != nil {
		t.Fatalf("default team scope: %+v", e.Query)
	}

	// Limits: the ref is the Team (or the key's user), never the client's.
	e = f.echo(t, http.MethodGet, team+"/limits?kind=team_member&ref=other", "")
	if e.Query["ref"][0] != f.team || e.Query["kind"][0] != "team_member" {
		t.Fatalf("team limits: %+v", e.Query)
	}
	if code, _ := f.do(t, http.MethodPut, team+"/limits/model", `{}`); code != http.StatusBadRequest {
		t.Fatalf("model limits through a team = %d, want 400", code)
	}
	key, err := f.tokens.CreateTokenForTeam("u-carol", "tb-share-carol", f.team, "carol", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	e = f.echo(t, http.MethodPut, team+"/keys/"+sharing.KeyID(key)+"/limits", `{}`)
	if e.Params["kind"] != "user" || e.Params["ref"] != "u-carol" {
		t.Fatalf("key limits: %+v", e.Params)
	}

	// The catalog carries its own path parameters over.
	e = f.echo(t, http.MethodGet, "/api/v2/teams/catalog/providers/p1", "")
	if e.Params["uuid"] != "p1" {
		t.Fatalf("catalog: %+v", e.Params)
	}

	if code, _ := f.do(t, http.MethodGet, "/api/v2/teams/nope/rules", ""); code != http.StatusNotFound {
		t.Fatalf("unknown team = %d, want 404", code)
	}
}

// Member usage is filtered by the Team a request was recorded under, named by
// the path only; the all-Teams route names none (T6).
func TestAPI_MemberUsageIsRecordedUnderTheTeam(t *testing.T) {
	f := newAPIFixture(t)
	team := "/api/v2/teams/" + f.team

	e := f.echo(t, http.MethodGet, team+"/members/usage/stats?group_by=team_user&team_id=other&user_id=u1", "")
	if got := e.Query["team_id"]; len(got) != 1 || got[0] != f.team || e.Query["user_id"][0] != "u1" || e.Query["group_by"][0] != "team_user" {
		t.Fatalf("member stats: %+v", e.Query)
	}
	e = f.echo(t, http.MethodGet, "/api/v2/teams/members/usage/stats?group_by=model&team_id=other", "")
	if e.Query["team_id"] != nil {
		t.Fatalf("all-teams stats keeps a client team_id: %+v", e.Query)
	}
	e = f.echo(t, http.MethodGet, team+"/members/usage/timeseries?interval=hour&scenario=openai", "")
	if e.Query["team_id"][0] != f.team || e.Query["scenario"][0] != "openai" || e.Query["interval"][0] != "hour" {
		t.Fatalf("member series: %+v", e.Query)
	}
	if e = f.echo(t, http.MethodGet, team+"/members/usage/performance?team_id=x", ""); e.Query["team_id"][0] != f.team {
		t.Fatalf("member performance: %+v", e.Query)
	}
	e = f.echo(t, http.MethodGet, team+"/members/usage/records?limit=5", "")
	if e.Query["team_id"][0] != f.team {
		t.Fatalf("member records: %+v", e.Query)
	}
	for _, gb := range []string{"", "scenario", "rule", "daily"} {
		if code, _ := f.do(t, http.MethodGet, team+"/members/usage/stats?group_by="+gb, ""); code != http.StatusBadRequest {
			t.Fatalf("group_by=%q = %d, want 400", gb, code)
		}
	}
	if code, _ := f.do(t, http.MethodGet, "/api/v2/teams/nope/members/usage/records", ""); code != http.StatusNotFound {
		t.Fatalf("unknown team = %d, want 404", code)
	}
}

func TestAPI_RegenerateOnlyTheTeamsKey(t *testing.T) {
	f := newAPIFixture(t)
	team := "/api/v2/teams/" + f.team
	own, err := f.tokens.CreateTokenForTeam("u-dan", "tb-share-dan", f.team, "dan", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := f.tokens.CreateTokenForTeam("u-eve", "tb-share-eve", db.DefaultTeamID, "eve", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := f.echo(t, http.MethodPost, team+"/keys/"+sharing.KeyID(own)+"/regenerate", ""); e.Params["token_id"] != own.TokenID {
		t.Fatalf("regenerate: %+v", e.Params)
	}
	if code, _ := f.do(t, http.MethodPost, team+"/keys/"+sharing.KeyID(foreign)+"/regenerate", ""); code != http.StatusNotFound {
		t.Fatalf("regenerate another team's key = %d, want 404", code)
	}
}

// A key string leaves only through reveal, for the Team's own live key, and
// every reveal is recorded (.design/team.md §14).
func TestAPI_RevealIsTheTeamsAndAudited(t *testing.T) {
	f := newAPIFixture(t)
	team := "/api/v2/teams/" + f.team
	var audits []map[string]any
	f.api.models.Audit = func(action string, details map[string]any, success bool, _ string) {
		audits = append(audits, map[string]any{"action": action, "key_id": details["key_id"], "success": success})
	}
	own, err := f.tokens.CreateTokenForTeam("u-fay", "tb-share-fayfayfayfay", f.team, "fay", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := f.tokens.CreateTokenForTeam("u-gus", "tb-share-gusgusgusgus", db.DefaultTeamID, "gus", "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	code, raw := f.do(t, http.MethodPost, team+"/keys/"+sharing.KeyID(own)+"/reveal", "")
	if code != http.StatusOK || !strings.Contains(string(raw), `"token":"tb-share-fayfayfayfay"`) {
		t.Fatalf("reveal own = %d: %s", code, raw)
	}
	if code, _ := f.do(t, http.MethodPost, team+"/keys/"+sharing.KeyID(foreign)+"/reveal", ""); code != http.StatusNotFound {
		t.Fatalf("reveal another team's key = %d, want 404", code)
	}
	if code, _ := f.do(t, http.MethodPost, team+"/keys/tb-share-fayfayfayfay/reveal", ""); code != http.StatusNotFound {
		t.Fatalf("a key string is not a key_id: %d", code)
	}
	if err := f.tokens.RevokeToken(own.TokenID, "gone"); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.do(t, http.MethodPost, team+"/keys/"+sharing.KeyID(own)+"/reveal", ""); code != http.StatusBadRequest {
		t.Fatalf("reveal a revoked key = %d, want 400", code)
	}
	// One record per reveal of the Team's key, refused ones too; never the value.
	if len(audits) != 2 || audits[0]["action"] != "sharing_key_reveal" || audits[0]["key_id"] != sharing.KeyID(own) || audits[0]["success"] != true || audits[1]["success"] != false {
		t.Fatalf("audits = %+v", audits)
	}
	if strings.Contains(fmt.Sprint(audits), "tb-share-fayfayfayfay") {
		t.Fatalf("an audit record holds the key: %+v", audits)
	}
}

func TestAPI_RequestRecordsAreTheTeams(t *testing.T) {
	f := newAPIFixture(t)
	team := "/api/v2/teams/" + f.team

	if code, raw := f.do(t, http.MethodGet, team+"/requests/mine", ""); code != http.StatusOK || !strings.Contains(string(raw), `"request_id":"mine"`) {
		t.Fatalf("own request = %d: %s", code, raw)
	}
	if code, _ := f.do(t, http.MethodGet, team+"/requests/theirs", ""); code != http.StatusNotFound {
		t.Fatalf("another scope's request = %d, want 404", code)
	}
	e := f.echo(t, http.MethodGet, team+"/requests/mine/trace", "")
	if e.Params["trace_id"] != "tr-mine" {
		t.Fatalf("trace: %+v", e.Params)
	}
	if code, _ := f.do(t, http.MethodGet, team+"/requests/theirs/trace", ""); code != http.StatusNotFound {
		t.Fatalf("another scope's trace = %d, want 404", code)
	}
}

// TestAliasTargetsExist keeps the Team API's borrowed routes and the server's
// in step: every route it runs must be in the root openapi.json, and the
// Team API itself must be there under /api/v2/teams.
func TestAliasTargetsExist(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`:([A-Za-z0-9_]+)`)
	for _, tg := range allTargets {
		path := param.ReplaceAllString(tg.path, "{$1}")
		if _, ok := spec.Paths[path][strings.ToLower(tg.method)]; !ok {
			t.Errorf("borrowed route %s %s is not in openapi.json", tg.method, path)
		}
	}
	if _, ok := spec.Paths["/api/v2/teams/{team_id}/rules"]["get"]; !ok {
		t.Error("openapi.json has no /api/v2/teams routes; regenerate it")
	}
	for path := range spec.Paths {
		if strings.HasPrefix(path, "/api/v1/teams") {
			t.Errorf("openapi.json still has %s; the Team API is /api/v2/teams", path)
		}
	}
}
