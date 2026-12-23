package protocoltest

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/routing/smartrouting"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestRoutingPipelineSmartBeforeLoadBalancerRuleShape(t *testing.T) {
	sc := routingPipelineSmartBeforeLoadBalancer()
	rule, err := sc.toRule()
	require.NoError(t, err)
	require.Equal(t, loadbalance.TacticTier, rule.GetTacticType())

	params, ok := rule.LBTactic.Params.(*typ.TierParams)
	require.True(t, ok)
	require.Equal(t, loadbalance.TacticRandom, params.WithinTierTactic)
	require.Equal(t, 0, rule.Services[0].Tier)
	require.Equal(t, 1, rule.SmartRouting[0].Services[0].Tier)
	require.Equal(t, 2, rule.SmartRouting[0].Services[1].Tier)
}

func TestRoutingRuleRejectsInvalidTactics(t *testing.T) {
	sc := routingPipelineSmartBeforeLoadBalancer()
	sc.Rule.LBTactic = "typo"
	_, err := sc.toRule()
	require.ErrorContains(t, err, "unknown lb_tactic")

	sc = routingPipelineSmartBeforeLoadBalancer()
	sc.Rule.LBTactic = "random"
	sc.Rule.WithinTierTactic = "random"
	_, err = sc.toRule()
	require.ErrorContains(t, err, "requires lb_tactic tier")
}

// TestRoutingFirstUserScenario checks the first-user harness scenario builds
// the rule the evaluator expects and the message program really puts the
// opening text and the final text in different turns — the property the
// latest-only request relies on to catch a first_user/latest_user mix-up.
func TestRoutingFirstUserScenario(t *testing.T) {
	sc := routingFirstUser()
	rule, err := sc.toRule()
	require.NoError(t, err)
	require.True(t, rule.SmartEnabled)
	require.Len(t, rule.SmartRouting, 2)
	require.Equal(t, smartrouting.PositionFirstUser, rule.SmartRouting[0].Ops[0].Position)
	require.Equal(t, smartrouting.PositionLatestUser, rule.SmartRouting[1].Ops[0].Position)
	for i := range rule.SmartRouting {
		require.NoError(t, smartrouting.ValidateSmartRouting(&rule.SmartRouting[i]))
	}

	body, err := buildRoutingBody(sc, sc.Requests[1]) // latest-only
	require.NoError(t, err)
	var parsed struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed))
	require.Len(t, parsed.Messages, 3)
	require.Equal(t, "user", parsed.Messages[0].Role)
	require.Equal(t, "ordinary opening", parsed.Messages[0].Content[0].Text)
	require.Equal(t, "assistant", parsed.Messages[1].Role)
	require.Equal(t, "now ROUTE-FIRST the tests", parsed.Messages[2].Content[0].Text)
}
