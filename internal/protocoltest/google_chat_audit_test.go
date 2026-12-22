package protocoltest

import "testing"

func TestGoogleChatAudit(t *testing.T) {
	for _, tc := range googleChatAuditCases() {
		t.Run(tc.name, func(t *testing.T) { tc.run(t, NewTestEnv(t)) })
	}
}
