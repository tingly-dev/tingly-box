package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestTeamScopeGuard walks the v1 table of .design/team-remote-hosts.md T6:
// reads stay, changes to Team data and member-usage queries are refused, and
// the same routes outside a Team still work.
func TestTeamScopeGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddRule(typ.Rule{Scenario: "team:t1", RequestModel: "team-rule", Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddRule(typ.Rule{Scenario: typ.ScenarioOpenAI, RequestModel: "own-rule", Active: true}); err != nil {
		t.Fatal(err)
	}
	var teamRule, ownRule string
	for _, r := range cfg.GetRequestConfigs() {
		switch r.RequestModel {
		case "team-rule":
			teamRule = r.UUID
		case "own-rule":
			ownRule = r.UUID
		}
	}

	s := &Server{config: cfg}
	router := gin.New()
	g := router.Group("/api/v1")
	g.Use(s.teamScopeGuard())
	reached := func(c *gin.Context) { c.Status(http.StatusTeapot) }
	for _, r := range []struct{ method, path string }{
		{"GET", "/rules"}, {"POST", "/rule"}, {"GET", "/rule/:uuid"}, {"POST", "/rule/:uuid"}, {"DELETE", "/rule/:uuid"},
		{"POST", "/rules/reorder"},
		{"GET", "/scenario/:scenario"}, {"POST", "/scenario/:scenario"}, {"GET", "/scenario/:scenario/flags"},
		{"PUT", "/scenario/:scenario/flag/:flag"}, {"PUT", "/scenario/:scenario/string-flag/:flag"},
		{"GET", "/tokens"}, {"POST", "/tokens"}, {"GET", "/tokens/:token_id"}, {"DELETE", "/tokens/:token_id"},
		{"PUT", "/tokens/:token_id/enable"}, {"PUT", "/tokens/:token_id/team"}, {"POST", "/tokens/:token_id/regenerate"},
		{"PUT", "/tokens/:token_id/permissions/:permission"},
		{"GET", "/limit-policies"}, {"PUT", "/limit-policies/:kind/:ref"}, {"DELETE", "/limit-policies/:kind/:ref"},
		{"GET", "/limits/status"},
		{"GET", "/usage/stats"}, {"GET", "/usage/timeseries"}, {"GET", "/usage/performance"}, {"GET", "/usage/records"}, {"DELETE", "/usage/records"},
		{"GET", "/requests"},
		{"GET", "/credentials"}, {"POST", "/credentials/reveal"}, {"POST", "/credentials/rotate"},
	} {
		g.Handle(r.method, r.path, reached)
	}

	for _, tc := range []struct {
		method, path, body string
		refused            bool
	}{
		// Rules: reads stay; a Team's rule is not created, changed, moved into, deleted or reordered.
		{"GET", "/api/v1/rules?scenario=team:t1", "", false},
		{"GET", "/api/v1/rule/" + teamRule, "", false},
		{"POST", "/api/v1/rule", `{"scenario":"team:t1","request_model":"x"}`, true},
		{"POST", "/api/v1/rule", `{"scenario":"team","request_model":"x"}`, true},
		{"POST", "/api/v1/rule", `{"scenario":"openai","request_model":"x"}`, false},
		{"POST", "/api/v1/rule/" + teamRule, `{"scenario":"openai"}`, true},
		{"DELETE", "/api/v1/rule/" + teamRule, "", true},
		{"POST", "/api/v1/rule/" + ownRule, `{"scenario":"team:t1"}`, true},
		{"POST", "/api/v1/rule/" + ownRule, `{"scenario":"openai"}`, false},
		{"DELETE", "/api/v1/rule/" + ownRule, "", false},
		{"POST", "/api/v1/rules/reorder", `{"scenario":"team:t1","ordered_uuids":[]}`, true},
		{"POST", "/api/v1/rules/reorder", `{"scenario":"openai","ordered_uuids":[]}`, false},
		// Scenario settings of a Team.
		{"GET", "/api/v1/scenario/team:t1", "", false},
		{"GET", "/api/v1/scenario/team:t1/flags", "", false},
		{"POST", "/api/v1/scenario/team:t1", `{}`, true},
		{"PUT", "/api/v1/scenario/team/flag/x", `{}`, true},
		{"PUT", "/api/v1/scenario/team:t1/string-flag/x", `{}`, true},
		{"PUT", "/api/v1/scenario/claude_code/flag/x", `{}`, false},
		{"PUT", "/api/v1/scenario/teamwork/flag/x", `{}`, false},
		// Sharing Keys: read-only.
		{"GET", "/api/v1/tokens", "", false},
		{"GET", "/api/v1/tokens/k1", "", false},
		{"POST", "/api/v1/tokens", `{"display_name":"a"}`, true},
		{"DELETE", "/api/v1/tokens/k1", "", true},
		{"PUT", "/api/v1/tokens/k1/enable", "", true},
		{"PUT", "/api/v1/tokens/k1/team", `{}`, true},
		{"POST", "/api/v1/tokens/k1/regenerate", "", true},
		{"PUT", "/api/v1/tokens/k1/permissions/quota", "", true},
		// Limits: Team, member and key-holder policies are not changed here; model ones are.
		{"GET", "/api/v1/limit-policies?kind=team", "", false},
		{"GET", "/api/v1/limits/status", "", false},
		{"PUT", "/api/v1/limit-policies/team/t1", `{}`, true},
		{"PUT", "/api/v1/limit-policies/team_member/t1", `{}`, true},
		{"DELETE", "/api/v1/limit-policies/user/u1", "", true},
		{"PUT", "/api/v1/limit-policies/model/gpt", `{}`, false},
		// Usage: member-usage queries move to Team; the rest stays.
		{"GET", "/api/v1/usage/stats?group_by=model", "", false},
		{"GET", "/api/v1/usage/stats?group_by=scenario&scenario=team:t1", "", false},
		{"GET", "/api/v1/usage/stats?group_by=team_user", "", true},
		{"GET", "/api/v1/usage/stats?team_id=t1&group_by=model", "", true},
		{"GET", "/api/v1/usage/timeseries?team_id=t1", "", true},
		{"GET", "/api/v1/usage/performance?team_id=t1", "", true},
		{"GET", "/api/v1/usage/records?team_id=t1", "", true},
		{"DELETE", "/api/v1/usage/records?team_id=t1", "", true},
		{"GET", "/api/v1/usage/records?user_id=u1", "", false},
		{"GET", "/api/v1/requests?scenario=team:t1", "", false},
		// Credentials: Team keys are not revealed or rotated here.
		{"GET", "/api/v1/credentials?kind=system", "", false},
		{"POST", "/api/v1/credentials/reveal", `{"id":"sharing:1"}`, true},
		{"POST", "/api/v1/credentials/rotate", `{"id":"sharing:1"}`, true},
		{"POST", "/api/v1/credentials/reveal", `{"id":"system:model_token"}`, false},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		want := http.StatusTeapot
		if tc.refused {
			want = http.StatusForbidden
		}
		if w.Code != want {
			t.Errorf("%s %s %s = %d, want %d: %s", tc.method, tc.path, tc.body, w.Code, want, w.Body.String())
		}
		if tc.refused && !strings.Contains(w.Body.String(), "/api/v2/teams") {
			t.Errorf("%s %s: refusal does not point to /api/v2/teams: %s", tc.method, tc.path, w.Body.String())
		}
	}
}

// The body a refused check read is still the handler's when it passes.
func TestTeamScopeGuardKeepsTheBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{}
	router := gin.New()
	var got string
	router.POST("/api/v1/rule", s.teamScopeGuard(), func(c *gin.Context) {
		raw, _ := io.ReadAll(c.Request.Body)
		got = string(raw)
	})
	body := `{"scenario":"openai","request_model":"m"}`
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/v1/rule", strings.NewReader(body)))
	if got != body {
		t.Fatalf("handler body = %q, want %q", got, body)
	}
}
