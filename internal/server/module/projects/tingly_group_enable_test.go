package projects

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// A group the operator enabled under Remote > Who can control this bot — the
// Group's Remote Control set to allow and a member added as a controller, the
// writes the Web makes — is answered. Only the access model is written: the
// old per-chat whitelist (Telegram's /join) is not, and must not be needed.
// Before the fix every message in such a group got "This group is not
// enabled", on every platform but Telegram, where /join was the only way out.
func TestTinglyGroupEnabledOnTheWebIsAnswered(t *testing.T) {
	h := newTinglyProjectsHarness(t)
	alice := h.env.NewUser("alice")
	chat := h.env.NewGroup("eng", alice).Chat(h.chosenID)
	ctx, store := context.Background(), h.stores.BotAccess()

	// Not enabled yet: the first message discovers the group and is dropped
	// silently by the access gate.
	chat.SendTextAs(alice, "hello")
	chat.ExpectNoEvent(300*time.Millisecond, tingly.EventSend)

	groups, err := store.ListGroups(ctx, h.chosenID)
	require.NoError(t, err)
	var group access.Group
	for _, g := range groups {
		if g.ExternalGroupID == chat.ChatID {
			group = g
		}
	}
	require.NotEmpty(t, group.ID, "the group was discovered by its first message")
	require.False(t, h.stores.RemoteChats().IsWhitelisted(chat.ChatID), "the fixture must not use the legacy whitelist")

	require.NoError(t, store.SetGroupCapability(ctx, h.chosenID, group.ID, access.CapabilityRemoteControl, access.EffectAllow))
	_, err = store.AddGroupActor(ctx, h.chosenID, group.ID, alice.ID, "alice", "Controller")
	require.NoError(t, err)
	require.NoError(t, h.bridge.ToFolder(agent.ChatRef{Platform: "tingly", BotUUID: h.chosenID, ChatID: chat.ChatID}, h.workdir, true))

	chat.Drain()
	chat.SendTextAs(alice, "start")
	reply := chat.WaitText(10 * time.Second)
	require.NotContains(t, reply.Text, "not enabled")
	reply.AssertContains(t, "Harness reply: start")
}

// The contrast: a direct chat on the same bot (pairing off) is answered with
// no operator step at all.
func TestTinglyDirectChatIsAnsweredWithoutWhitelist(t *testing.T) {
	h := newTinglyProjectsHarness(t)
	alice := h.env.NewUser("alice")
	chat := alice.OpenDM(h.chosenID)
	require.NoError(t, h.bridge.ToFolder(agent.ChatRef{Platform: "tingly", BotUUID: h.chosenID, ChatID: chat.ChatID}, h.workdir, true))

	chat.SendTextAs(alice, "start")
	chat.WaitText(10*time.Second).AssertContains(t, "Harness reply: start")
}
