package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only the user's own messages count: the web and a chat, not the
// coordinator's, another thread's or the system's, and not a subagent's.
func TestUserMessagesCountsOnlyTheUsersOwn(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	th := &Thread{Title: "W", Agent: AgentClaudeCode}
	require.NoError(t, s.CreateThread(th))

	n, last, err := s.UserMessages(th.ID)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.True(t, last.IsZero())

	for _, e := range []ThreadEvent{
		{Kind: EvUser, Content: "task", Source: SourceThread, SourceRef: "main"},
		{Kind: EvUser, Content: "web"},
		{Kind: EvUser, Content: "sub", Parent: "call1"},
		{Kind: EvUser, Content: "sys", Source: SourceSystem},
		{Kind: EvAssistant, Content: "reply"},
		{Kind: EvUser, Content: "chat", Source: SourceIM},
	} {
		e.ThreadID = th.ID
		require.NoError(t, s.AddThreadEvent(&e))
	}
	n, last, err = s.UserMessages(th.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	events, err := s.ListThreadEvents(th.ID)
	require.NoError(t, err)
	assert.True(t, last.Equal(events[len(events)-1].CreatedAt), "the latest is the chat message")
}
