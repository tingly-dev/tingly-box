package protocoltest

import "testing"

func TestAntigravityResponsesRoundtrip(t *testing.T) {
	for _, tc := range antigravityResponsesCases() {
		t.Run(tc.name, func(t *testing.T) { tc.run(t, NewTestEnv(t)) })
	}
}
