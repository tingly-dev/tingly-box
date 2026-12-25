package project

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// askApproval is the Approver of a running service: a card in the thread's
// transcript that the turn waits on, answered like any other approval.
func (m *Threads) askApproval(ctx context.Context, threadID string, a links.Approval) (bool, string, error) {
	if a.Key != "" && m.isAllowed(threadID, a.Key) {
		return true, "", nil
	}
	ans, err := m.prompter(threadID).wait(ctx, db.EvApproval, a.Tool, a.Summary, requestPayload{
		RequestID: uuid.NewString(), Tool: a.Tool, Input: a.Input, Reason: a.Reason, State: "pending",
	})
	if err != nil {
		return false, "", err
	}
	if !ans.Allow {
		return false, strings.TrimSpace(ans.Answer), nil
	}
	if ans.Scope == "thread" && a.Key != "" {
		m.allow(threadID, a.Key)
	}
	return true, "", nil
}
