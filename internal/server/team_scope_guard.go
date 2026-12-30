package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Team data is Team's API's (.design/team-remote-hosts.md T6): on v1, reads
// stay and a change to Team data is refused, as is a member-usage query. The
// Team API runs the v1 handlers directly, so its own calls never pass here;
// this sits only on v1's groups, after user auth.

// teamLimitKinds are the limit policies of a Team, its members, or a key's
// holder (every Sharing Key belongs to a Team).
var teamLimitKinds = map[string]bool{"team": true, "team_member": true, "user": true}

func (s *Server) teamScopeGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if why := s.teamScopeOf(c); why != "" {
			apierr.Message(c, http.StatusForbidden, why+"; Team data is managed under /api/v2/teams")
			c.Abort()
			return
		}
		c.Next()
	}
}

// teamScopeOf says why the request may not run on v1, or "" when it may.
func (s *Server) teamScopeOf(c *gin.Context) string {
	method, path := c.Request.Method, c.FullPath()
	write := method != http.MethodGet && method != http.MethodHead
	switch {
	case path == "/api/v1/rule" && method == http.MethodPost,
		path == "/api/v1/rules/reorder" && method == http.MethodPost:
		if isTeamScenario(bodyString(c, "scenario")) {
			return "a Team's rules are not changed here"
		}
	case path == "/api/v1/rule/:uuid" && write:
		if s.config != nil {
			if r := s.config.GetRuleByUUID(c.Param("uuid")); r != nil && isTeamScenario(string(r.GetScenario())) {
				return "a Team's rules are not changed here"
			}
		}
		if method == http.MethodPost && isTeamScenario(bodyString(c, "scenario")) {
			return "a rule is not moved into a Team here"
		}
	case strings.HasPrefix(path, "/api/v1/scenario/:scenario") && write:
		if isTeamScenario(c.Param("scenario")) {
			return "a Team's settings are not changed here"
		}
	case strings.HasPrefix(path, "/api/v1/tokens") && write:
		return "Sharing Keys belong to Teams"
	case path == "/api/v1/limit-policies/:kind/:ref" && write:
		if teamLimitKinds[c.Param("kind")] {
			return "Team and key limits are not changed here"
		}
	case strings.HasPrefix(path, "/api/v1/usage/"):
		if c.Query("team_id") != "" || c.Query("group_by") == "team_user" {
			return "member usage is read from the Team routes"
		}
	case path == "/api/v1/credentials/reveal" || path == "/api/v1/credentials/rotate":
		if strings.HasPrefix(bodyString(c, "id"), "sharing:") {
			return "Sharing Keys belong to Teams"
		}
	}
	return ""
}

// isTeamScenario is true for "team" and "team:<id>".
func isTeamScenario(s string) bool {
	base, _, _ := strings.Cut(s, typ.ProfileSeparator)
	return base == string(typ.ScenarioTeam)
}

// bodyString reads one top-level string field of a JSON body and puts the
// body back for the handler.
func bodyString(c *gin.Context, field string) string {
	if c.Request.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(c.Request.Body)
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	v, _ := body[field].(string)
	return v
}
