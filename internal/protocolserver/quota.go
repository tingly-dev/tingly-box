package protocolserver

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// QuotaReader reads stored provider quota; it never fetches upstream, so the
// quota endpoint cannot drive requests to the vendors behind this box. It is
// the display read, freshness annotated: RelayUsage relays only fresh readings
// as current and passes a last-known one on with its error and freshness kept
// (.design/quota-freshness.md).
type QuotaReader interface {
	GetQuota(ctx context.Context, providerUUID string) (*quota.ProviderUsage, error)
}

// AccountPermissionReader reports the permissions granted to a sharing-key
// account.
type AccountPermissionReader interface {
	HasPermission(tokenID string, permission typ.AccountPermission) (bool, error)
}

// HandleScenarioQuota serves GET /tingly/:scenario[/v1]/quota: the quota of
// the providers behind the scenario's rules, relayed as one
// ProviderUsage for a downstream tingly-box to display
// (.design/quota-relay.md). The owner's model token always reads it; a
// sharing key reads it only when that account has been granted
// typ.PermissionQuotaRead (default deny).
func (ph *ProtocolHandler) HandleScenarioQuota(c *gin.Context) {
	if c.GetString(constant.CtxKeyAuthKind) == constant.AuthKindSharingKey &&
		!ph.accountHasPermission(c, typ.PermissionQuotaRead) {
		writeErrorResponse(c, http.StatusForbidden, ErrorResponse{Error: ErrorDetail{Message: "Quota is not shared with this account", Type: "forbidden_error"}})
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

// accountHasPermission checks the permission of the account authenticated by
// the current sharing key. No reader, no account ID or a lookup error all
// deny.
func (ph *ProtocolHandler) accountHasPermission(c *gin.Context, permission typ.AccountPermission) bool {
	if ph.deps.AccountPermissions == nil {
		return false
	}
	tokenID := c.GetString(constant.CtxKeyAccountID)
	if tokenID == "" {
		return false
	}
	granted, err := ph.deps.AccountPermissions.HasPermission(tokenID, permission)
	return err == nil && granted
}
