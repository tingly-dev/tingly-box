package command

import (
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestFilterQuotaRelevant_ExcludesVirtualModels guards the fix: builtin
// vmodel providers (auth type vmodel) never make an outbound call, so they
// can never report quota — they used to show up in `quota` / `quota --all`
// as a permanent "Error: no data" row regardless of provider category.
func TestFilterQuotaRelevant_ExcludesVirtualModels(t *testing.T) {
	providers := []*typ.Provider{
		{Name: "vmodel-anthropic", AuthType: typ.AuthTypeVirtual},
		{Name: "vmodel-openai", AuthType: typ.AuthTypeVirtual},
		{Name: "real-api-key", AuthType: typ.AuthTypeAPIKey},
		{Name: "real-oauth", AuthType: typ.AuthTypeOAuth},
		{Name: "legacy-empty-authtype"}, // AuthType == "" defaults to api_key
	}

	got := filterQuotaRelevant(providers)

	names := make(map[string]bool, len(got))
	for _, p := range got {
		if p.IsVirtual() {
			t.Errorf("filterQuotaRelevant() kept virtual-model provider %q", p.Name)
		}
		names[p.Name] = true
	}
	for _, want := range []string{"real-api-key", "real-oauth", "legacy-empty-authtype"} {
		if !names[want] {
			t.Errorf("filterQuotaRelevant() dropped non-virtual provider %q", want)
		}
	}
	if len(got) != 3 {
		t.Errorf("filterQuotaRelevant() returned %d providers, want 3", len(got))
	}
}

// TestRunQuotaShowProvider_NoData_NoError is the regression for the
// `quota <name>` vs `quota --all` inconsistency: a provider with no quota
// data yet made `quota <name>` hard-error ("failed to get quota: usage not
// found") while `quota --all` rendered the exact same condition as a
// friendly "no data — run 'quota' to fetch" line. Both must behave the
// same way for the same underlying state.
func TestRunQuotaShowProvider_NoData_NoError(t *testing.T) {
	am := newTestAppManager(t)
	uuid, err := addProviderForTest(am, "openai", "https://api.openai.com", "tok", protocol.APIStyleOpenAI)
	if err != nil {
		t.Fatalf("addProviderForTest: %v", err)
	}

	var runErr error
	withSilencedStdout(t, func() {
		// refresh=false: no quota data has ever been fetched or stored for
		// this brand-new provider, and we don't want this test making a
		// real network call.
		runErr = runQuotaShowProvider(am, uuid, false)
	})
	if runErr != nil {
		t.Fatalf("runQuotaShowProvider with no quota data yet should not error, got: %v", runErr)
	}
}

// A reading kept past a refused fetch is printed with a line saying it is not
// current, so no reader (a person or an agent) takes it for current quota.
func TestNotCurrentLine(t *testing.T) {
	windows := []*quota.UsageWindow{{Type: quota.WindowTypeSession, Used: 30, Limit: 100}}
	failed := time.Now()
	kept := &quota.ProviderUsage{FetchedAt: failed.Add(-3 * time.Hour), LastError: "unexpected status code: 403", LastErrorAt: &failed, Windows: windows}
	if line := notCurrentLine(kept); !strings.Contains(line, "not current") || !strings.Contains(line, "unauthorized") {
		t.Errorf("kept reading: line = %q, want a not-current line naming unauthorized", line)
	}
	if line := notCurrentLine(&quota.ProviderUsage{FetchedAt: time.Now(), Windows: windows}); line != "" {
		t.Errorf("fresh reading: line = %q, want none", line)
	}
	if line := notCurrentLine(&quota.ProviderUsage{LastError: "boom", LastErrorAt: &failed}); line != "" {
		t.Errorf("no figures: line = %q, want none (the error line says it all)", line)
	}
}
