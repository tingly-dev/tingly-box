package protocolserver

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// QuotaReader reads stored provider quota; it never fetches upstream, so the
// quota endpoint cannot drive requests to the vendors behind this box.
type QuotaReader interface {
	GetQuota(ctx context.Context, providerUUID string) (*quota.ProviderUsage, error)
}

// TeamPermissionReader reports the permissions granted to a team account.
type TeamPermissionReader interface {
	HasPermission(teamID string, permission db.TeamPermission) (bool, error)
}

// HandleScenarioQuota serves GET /tingly/:scenario[/v1]/quota: the quota of
// the providers behind the scenario's rules, relayed as one
// ProviderUsage for a downstream tingly-box to display
// (.design/quota-relay.md). The owner's model token always reads it; a
// sharing key reads it only when its team has been granted
// TeamPermissionFetchQuota (default deny).
func (ph *ProtocolHandler) HandleScenarioQuota(c *gin.Context) {
	if c.GetString(constant.CtxKeyAuthKind) == constant.AuthKindSharingKey &&
		!ph.teamHasPermission(c, db.TeamPermissionFetchQuota) {
		writeErrorResponse(c, http.StatusForbidden, ErrorResponse{Error: ErrorDetail{Message: "Quota is not shared with this sharing key", Type: "forbidden_error"}})
		return
	}
	if ph.deps.QuotaReader == nil {
		writeErrorResponse(c, http.StatusServiceUnavailable, ErrorResponse{Error: ErrorDetail{Message: "Quota is not available on this server", Type: "service_unavailable"}})
		return
	}

	scenario := typ.RuleScenario(c.Param("scenario"))
	seen := make(map[string]bool)
	var upstreams []*quota.ProviderUsage
	for _, rule := range ph.deps.Config.GetRequestConfigs() {
		if !rule.Active || rule.GetScenario() != scenario {
			continue
		}
		for _, svc := range rule.GetServices() {
			if svc == nil || !svc.Active || seen[svc.Provider] {
				continue
			}
			seen[svc.Provider] = true
			if usage, err := ph.deps.QuotaReader.GetQuota(c.Request.Context(), svc.Provider); err == nil {
				upstreams = append(upstreams, usage)
			}
		}
	}
	c.JSON(http.StatusOK, quota.RelayUsage(upstreams))
}

// teamHasPermission checks the permission of the team account authenticated by
// the current sharing key. No reader, no team ID or a lookup error all deny.
func (ph *ProtocolHandler) teamHasPermission(c *gin.Context, permission db.TeamPermission) bool {
	if ph.deps.TeamPermissions == nil {
		return false
	}
	teamID := c.GetString(constant.CtxKeyTeamID)
	if teamID == "" {
		return false
	}
	granted, err := ph.deps.TeamPermissions.HasPermission(teamID, permission)
	return err == nil && granted
}
