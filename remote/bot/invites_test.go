package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func inviteTestManager(now *time.Time, opts ...GroupInviteOption) *GroupInviteManager {
	opts = append(opts, WithGroupInviteClock(func() time.Time { return *now }))
	return NewGroupInviteManager(opts...)
}

func TestGroupInviteMintVerifySingleUse(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now)

	invite, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)
	require.NotEmpty(t, invite.Code)
	require.NotEmpty(t, invite.ID)
	require.Equal(t, "bot-1", invite.BotUUID)
	require.Equal(t, "group-1", invite.GroupID)
	require.Equal(t, "operator", invite.CreatedBy)

	current, ok := m.Current("bot-1", "group-1")
	require.True(t, ok)
	require.Equal(t, invite.Code, current.Code)

	// Redeemed case-insensitively, with surrounding space; the returned copy
	// never echoes the secret.
	got, err := m.Verify("bot-1", "group-1", "bob", "  "+strings.ToLower(invite.Code)+"  ")
	require.NoError(t, err)
	require.Equal(t, invite.ID, got.ID)
	require.Equal(t, "operator", got.CreatedBy)
	require.Empty(t, got.Code)

	// Single use.
	_, err = m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.ErrorIs(t, err, ErrGroupInviteMissing)
	_, ok = m.Current("bot-1", "group-1")
	require.False(t, ok)
}

func TestGroupInviteIsBoundToOneGroup(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now)
	invite, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)

	_, err = m.Verify("bot-1", "group-2", "bob", invite.Code)
	require.ErrorIs(t, err, ErrGroupInviteMissing, "a code for group-1 must not work in group-2")

	// The failed attempt in group-2 did not touch group-1's invite.
	got, err := m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.NoError(t, err)
	require.Equal(t, invite.ID, got.ID)
}

func TestGroupInviteExpires(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now, WithGroupInviteTTL(time.Minute))
	invite, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)

	now = now.Add(61 * time.Second)
	_, err = m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.ErrorIs(t, err, ErrGroupInviteExpired)

	// Current expires on read too.
	now = time.Unix(1700000000, 0)
	second, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)
	require.NotEqual(t, invite.Code, second.Code)
	now = now.Add(2 * time.Minute)
	_, ok := m.Current("bot-1", "group-1")
	require.False(t, ok)
}

func TestGroupInviteFailuresLockOutOnlyThatSender(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now,
		WithGroupInviteMaxFails(2), WithGroupInviteLockout(time.Minute))
	invite, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)

	for i := 0; i < 2; i++ {
		_, err := m.Verify("bot-1", "group-1", "mallory", "WRONG-CODE")
		require.ErrorIs(t, err, ErrGroupInviteMismatch)
	}
	_, err = m.Verify("bot-1", "group-1", "mallory", invite.Code)
	require.ErrorIs(t, err, ErrGroupInviteLocked, "even the right code waits out the lockout")

	// Another member is unaffected and may consume the invite.
	_, err = m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.NoError(t, err)
}

func TestGroupInviteLockoutEnds(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now,
		WithGroupInviteMaxFails(2), WithGroupInviteLockout(time.Minute))
	invite, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)

	for i := 0; i < 2; i++ {
		_, err := m.Verify("bot-1", "group-1", "bob", "WRONG-CODE")
		require.ErrorIs(t, err, ErrGroupInviteMismatch)
	}
	_, err = m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.ErrorIs(t, err, ErrGroupInviteLocked)

	now = now.Add(61 * time.Second)
	_, err = m.Verify("bot-1", "group-1", "bob", invite.Code)
	require.NoError(t, err, "the lockout window has passed")
}

func TestGroupInviteMintRotatesAndRevoke(t *testing.T) {
	now := time.Unix(1700000000, 0)
	m := inviteTestManager(&now)

	first, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)
	second, err := m.Mint("bot-1", "group-1", "operator")
	require.NoError(t, err)
	require.NotEqual(t, first.Code, second.Code)

	_, err = m.Verify("bot-1", "group-1", "bob", first.Code)
	require.ErrorIs(t, err, ErrGroupInviteMismatch, "rotating invalidates the previous code")

	require.True(t, m.Revoke("bot-1", "group-1"))
	require.False(t, m.Revoke("bot-1", "group-1"), "revoking twice reports nothing active")
	_, err = m.Verify("bot-1", "group-1", "bob", second.Code)
	require.ErrorIs(t, err, ErrGroupInviteMissing)
}

func TestGroupInviteNilAndMissingInputs(t *testing.T) {
	var m *GroupInviteManager
	_, err := m.Mint("bot-1", "group-1", "")
	require.ErrorIs(t, err, ErrGroupInviteMissing)
	_, err = m.Verify("bot-1", "group-1", "bob", "CODE")
	require.ErrorIs(t, err, ErrGroupInviteMissing)
	require.False(t, m.Revoke("bot-1", "group-1"))
	_, ok := m.Current("bot-1", "group-1")
	require.False(t, ok)
}
