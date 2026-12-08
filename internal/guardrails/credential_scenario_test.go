package guardrails

import (
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	"testing"
)

func TestCredentialCacheProfileScenario(t *testing.T) {
	g := &Guardrails{}
	g.SetCredentialCache(BuildCredentialCache([]guardrailscore.ProtectedCredential{{ID: "test", Secret: "fictional-secret", Enabled: true}}, []string{"claude_code"}))
	if got := g.CredentialMaskCredentials("claude_code:profile-1"); len(got) != 1 || got[0].Secret != "fictional-secret" {
		t.Fatalf("profile credential lookup: %v", got)
	}
}
