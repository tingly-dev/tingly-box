package protocolserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

type fakeQuotaReader map[string]*quota.ProviderUsage

func (f fakeQuotaReader) GetQuota(_ context.Context, uuid string) (*quota.ProviderUsage, error) {
	if u, ok := f[uuid]; ok {
		return u, nil
	}
	return nil, quota.ErrProviderUnsupported
}

type fakeAccountPermissions map[string][]typ.AccountPermission

func (f fakeAccountPermissions) HasPermission(tokenID string, permission typ.AccountPermission) (bool, error) {
	return slices.Contains(f[tokenID], permission), nil
}

func TestHandleScenarioQuota(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	add := func(model string, scenario typ.RuleScenario, provider string) {
		if err := cfg.AddRequestConfig(typ.Rule{UUID: model, Scenario: scenario, RequestModel: model, Active: true,
			Services: []*loadbalance.Service{{Provider: provider, Model: model, Active: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	add("opus", typ.ScenarioTeam, "anthropic") // two team models on one account
	add("sonnet", typ.ScenarioTeam, "anthropic")
	add("other", typ.ScenarioClaudeCode, "openrouter") // another scenario: out of scope

	window := &quota.UsageWindow{Key: "5h", Label: "5h", Kind: quota.WindowKindLimit, Used: 300, Limit: 1000}
	h := NewHandler(ProtocolHandlerDeps{Config: cfg, QuotaReader: fakeQuotaReader{
		"anthropic": {ProviderName: "Acme Corp Max", ProviderType: quota.ProviderTypeAnthropic,
			ProviderUUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", Freshness: quota.FreshnessFresh, Windows: []*quota.UsageWindow{window}},
		"openrouter": {Windows: []*quota.UsageWindow{window}},
	}, AccountPermissions: fakeAccountPermissions{
		"account-granted":          {typ.PermissionQuotaRead},
		"account-other-permission": {typ.AccountPermission("something_else")},
	}})
	call := func(authKind, accountID string) *httptest.ResponseRecorder {
		router := gin.New()
		router.GET("/tingly/:scenario/quota", func(c *gin.Context) {
			c.Set(constant.CtxKeyAuthKind, authKind)
			if accountID != "" {
				c.Set(constant.CtxKeyAccountID, accountID)
			}
		}, h.HandleScenarioQuota)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tingly/team/quota", nil))
		return rec
	}

	// Sharing keys are denied by default, including an account with some
	// other permission and one the reader does not know.
	for _, accountID := range []string{"", "account-no-permission", "account-other-permission"} {
		if rec := call(constant.AuthKindSharingKey, accountID); rec.Code != http.StatusForbidden {
			t.Fatalf("sharing key %q: status = %d, want 403", accountID, rec.Code)
		}
	}
	// A granted account may read the same relayed view.
	if rec := call(constant.AuthKindSharingKey, "account-granted"); rec.Code != http.StatusOK {
		t.Fatalf("granted sharing key: status = %d: %s", rec.Code, rec.Body.String())
	}
	rec := call(constant.AuthKindGlobalModelToken, "")
	var u quota.ProviderUsage
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &u) != nil {
		t.Fatalf("owner: status = %d: %s", rec.Code, rec.Body.String())
	}
	// Labelled by quota type and UUID tail, never the owner's provider name
	// (.design/quota-relay.md).
	if len(u.Windows) != 1 || u.Windows[0].Label != "anthropic eeeeeeeeeeee · 5h" || u.Windows[0].Used != 30 {
		t.Errorf("windows = %+v, want the shared account once, as a percentage", u.Windows)
	}
	if u.LastError != "" || u.Freshness != quota.FreshnessFresh {
		t.Errorf("relay of a fresh reading: last_error=%q freshness=%q, want current", u.LastError, u.Freshness)
	}
	if body := rec.Body.String(); strings.Contains(body, "Acme Corp") {
		t.Errorf("relay leaks the provider name: %s", body)
	}
}
