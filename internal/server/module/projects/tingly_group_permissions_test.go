package projects

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly/testenv"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// groupPermFixture is a whitelisted, remote-control-enabled group with alice
// as a controller (start + approve, no privileged by default) and optionally
// bob as a second controller. The group is bound explicitly to the bot's
// working folder before the first message, because handing a group the
// default folder is privileged.
type groupPermFixture struct {
	h     *tinglyProjectsHarness
	chat  *testenv.Chat
	group access.Group
	alice *testenv.User
	bob   *testenv.User
	// actors maps a user to their internal GroupActor id.
	actors map[*testenv.User]string
}

func (f *groupPermFixture) setPerm(t *testing.T, u *testenv.User, action access.ActionName, allow bool) {
	t.Helper()
	effect := access.EffectDeny
	if allow {
		effect = access.EffectAllow
	}
	id, ok := f.actors[u]
	require.True(t, ok, "user %s is not a group actor", u.ID)
	require.NoError(t, f.h.stores.BotAccess().SetGroupActorPermission(context.Background(), f.h.chosenID, f.group.ID, id,
		access.CapabilityRemoteControl, action, effect))
}

func (f *groupPermFixture) folder(t *testing.T) string {
	t.Helper()
	return f.h.currentFolder(t, f.chat)
}

func newGroupPermFixture(t *testing.T, withBob bool) *groupPermFixture {
	t.Helper()
	h := newTinglyProjectsHarness(t)
	alice, bob := h.env.NewUser("alice"), h.env.NewUser("bob")
	chat := h.env.NewGroup("eng", alice, bob).Chat(h.chosenID)
	require.NoError(t, h.stores.RemoteChats().AddToWhitelist(chat.ChatID, "tingly", alice.ID))

	ctx, store := context.Background(), h.stores.BotAccess()
	// The first message discovers the group; access is deny until the
	// operator enables it, so nothing is sent.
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
	require.NoError(t, store.SetGroupCapability(ctx, h.chosenID, group.ID, access.CapabilityRemoteControl, access.EffectAllow))

	actors := map[*testenv.User]string{}
	aliceActor, err := store.AddGroupActor(ctx, h.chosenID, group.ID, alice.ID, "alice", "Controller")
	require.NoError(t, err)
	actors[alice] = aliceActor.ID
	if withBob {
		bobActor, err := store.AddGroupActor(ctx, h.chosenID, group.ID, bob.ID, "bob", "Controller")
		require.NoError(t, err)
		actors[bob] = bobActor.ID
	}

	// Bind the shared folder explicitly (the Web's write), then start.
	require.NoError(t, h.bridge.ToFolder(agent.ChatRef{Platform: "tingly", BotUUID: h.chosenID, ChatID: chat.ChatID}, h.workdir, true))
	chat.SendTextAs(alice, "start")
	chat.WaitText(10*time.Second).AssertContains(t, "Harness reply: start")

	return &groupPermFixture{h: h, chat: chat, group: group, alice: alice, bob: bob, actors: actors}
}

// A group member the operator never added cannot trigger anything. Ordinary
// chat is not answered — the fail-closed unknown-role case in a real group —
// but a deliberate command gets the member's own IDs and how to be added, the
// bootstrap that makes binding possible at all. The command itself is still
// refused: the broadcast folder does not move.
func TestTinglyGroupUnregisteredMemberGetsIDOnCommand(t *testing.T) {
	f := newGroupPermFixture(t, false)
	f.chat.Drain()

	f.chat.SendTextAs(f.bob, "hello from a member nobody added")
	f.chat.ExpectNoEvent(500*time.Millisecond, tingly.EventSend)

	before := f.folder(t)
	f.chat.SendTextAs(f.bob, "/h")
	reply := f.chat.WaitText(10 * time.Second)
	reply.AssertContains(t, f.bob.ID)
	reply.AssertContains(t, "add you")
	require.Equal(t, before, f.folder(t), "the bootstrap does not run the command")
}

// A group invite binds the member who redeems it — never a name from the
// message — with the default Controller permissions: start and approve
// allowed, privileged still denied (so /cd cannot move the shared folder).
func TestTinglyGroupInviteBindsSenderWithDefaultPermissions(t *testing.T) {
	f := newGroupPermFixture(t, false)
	invite, err := f.h.manager.GroupInviteManager().Mint(f.h.chosenID, f.group.ID, "operator")
	require.NoError(t, err)

	f.chat.Drain()
	f.chat.SendTextAs(f.bob, "/bind "+invite.Code)
	f.chat.WaitText(10*time.Second).AssertContains(t, "authorized member")

	actors, err := f.h.stores.BotAccess().ListGroupActors(context.Background(), f.h.chosenID, f.group.ID)
	require.NoError(t, err)
	var bob *access.GroupActor
	for i := range actors {
		if actors[i].Actor.ExternalActorID == f.bob.ID {
			bob = &actors[i]
		}
	}
	require.NotNil(t, bob, "the redeemer is the actor that was added")
	effect := func(action access.ActionName) access.AccessEffect {
		for _, p := range bob.Permissions {
			if p.Action == action {
				return p.Effect
			}
		}
		return ""
	}
	require.Equal(t, access.EffectAllow, effect(access.ActionRemoteControlStart))
	require.Equal(t, access.EffectAllow, effect(access.ActionRemoteControlApprove))
	require.Equal(t, access.EffectDeny, effect(access.ActionRemoteControlPrivileged),
		"an invite never grants the shared folder/session permission")

	f.chat.SendTextAs(f.bob, "hello after invite")
	f.chat.WaitText(10*time.Second).AssertContains(t, "Harness reply: hello after invite")

	before := f.folder(t)
	f.chat.SendTextAs(f.bob, "/cd "+realTempDir(t))
	f.chat.WaitText(10*time.Second).AssertContains(t, needsPermission)
	require.Equal(t, before, f.folder(t), "privileged stays denied after an invite")
}

// The invite is single-use and binds only its sender: a code with an extra
// argument is refused, then the real sender consumes it, and a replay by
// another member fails without adding them.
func TestTinglyGroupInviteBindsOnlyTheSenderAndIsSingleUse(t *testing.T) {
	f := newGroupPermFixture(t, false)
	invite, err := f.h.manager.GroupInviteManager().Mint(f.h.chosenID, f.group.ID, "operator")
	require.NoError(t, err)

	f.chat.Drain()
	// A code followed by someone else's ID is not a code; nothing is bound.
	f.chat.SendTextAs(f.bob, "/bind "+invite.Code+" "+f.bob.ID)
	f.chat.WaitText(10*time.Second).AssertContains(t, "invalid or has expired")
	actors, err := f.h.stores.BotAccess().ListGroupActors(context.Background(), f.h.chosenID, f.group.ID)
	require.NoError(t, err)
	for _, a := range actors {
		require.NotEqual(t, f.bob.ID, a.Actor.ExternalActorID, "the malformed attempt bound nobody")
	}

	// The code itself still works for its sender.
	f.chat.SendTextAs(f.bob, "/bind "+invite.Code)
	f.chat.WaitText(10*time.Second).AssertContains(t, "authorized member")

	// A second member cannot replay the consumed code.
	carol := f.h.env.NewUser("carol")
	f.chat.SendTextAs(carol, "/bind "+invite.Code)
	f.chat.WaitText(10*time.Second).AssertContains(t, "invalid or has expired")
	actors, err = f.h.stores.BotAccess().ListGroupActors(context.Background(), f.h.chosenID, f.group.ID)
	require.NoError(t, err)
	for _, a := range actors {
		require.NotEqual(t, carol.ID, a.Actor.ExternalActorID, "a consumed code adds nobody else")
	}
}

// A code minted for one group does not work in another: the invite is bound to
// (bot, group), and the other group's members stay unbound.
func TestTinglyGroupInviteIsBoundToOneGroup(t *testing.T) {
	f := newGroupPermFixture(t, false)
	invite, err := f.h.manager.GroupInviteManager().Mint(f.h.chosenID, f.group.ID, "operator")
	require.NoError(t, err)

	other := f.h.env.NewGroup("other", f.bob).Chat(f.h.chosenID)
	other.SendTextAs(f.bob, "discover")
	other.ExpectNoEvent(300*time.Millisecond, tingly.EventSend)
	groups, err := f.h.stores.BotAccess().ListGroups(context.Background(), f.h.chosenID)
	require.NoError(t, err)
	var otherGroup access.Group
	for _, g := range groups {
		if g.ExternalGroupID == other.ChatID {
			otherGroup = g
		}
	}
	require.NotEmpty(t, otherGroup.ID)
	require.NoError(t, f.h.stores.BotAccess().SetGroupCapability(context.Background(), f.h.chosenID,
		otherGroup.ID, access.CapabilityRemoteControl, access.EffectAllow))
	other.Drain()

	other.SendTextAs(f.bob, "/bind "+invite.Code)
	other.WaitText(10*time.Second).AssertContains(t, "invalid or has expired")
	actors, err := f.h.stores.BotAccess().ListGroupActors(context.Background(), f.h.chosenID, otherGroup.ID)
	require.NoError(t, err)
	require.Empty(t, actors, "the other group gained no actor")
}

// A group whose Remote Control is off does not redeem a code and says nothing:
// a code cannot open a group the operator has not enabled.
func TestTinglyGroupInviteSilentWhenRemoteControlDisabled(t *testing.T) {
	f := newGroupPermFixture(t, false)
	invite, err := f.h.manager.GroupInviteManager().Mint(f.h.chosenID, f.group.ID, "operator")
	require.NoError(t, err)
	require.NoError(t, f.h.stores.BotAccess().SetGroupCapability(context.Background(), f.h.chosenID,
		f.group.ID, access.CapabilityRemoteControl, access.EffectDeny))

	f.chat.Drain()
	f.chat.SendTextAs(f.bob, "/bind "+invite.Code)
	f.chat.ExpectNoEvent(500*time.Millisecond, tingly.EventSend)
	actors, err := f.h.stores.BotAccess().ListGroupActors(context.Background(), f.h.chosenID, f.group.ID)
	require.NoError(t, err)
	for _, a := range actors {
		require.NotEqual(t, f.bob.ID, a.Actor.ExternalActorID)
	}
}

// A registered controller may talk, but /cd changes the folder every member
// shares, so it needs privileged and is refused with the missing permission.
func TestTinglyGroupMemberCannotChangeFolderWithoutPrivileged(t *testing.T) {
	f := newGroupPermFixture(t, true)
	before := f.folder(t)
	target := realTempDir(t)
	f.chat.Drain()

	f.chat.SendTextAs(f.bob, "/cd "+target)
	f.chat.WaitText(10*time.Second).AssertContains(t, needsPermission)
	require.Equal(t, before, f.folder(t), "a controller without privileged cannot move the group")
}

// The directory browser's "type a path" state is keyed by chat, so in a group
// one member can answer a prompt another opened. A start-only member sending
// the path must not complete the privileged bind (and must not learn whether
// the path exists). The browser starts at the group's bound folder, so the
// relative name resolves there for the privileged member.
func TestTinglyGroupStartOnlyMemberCannotCompleteWaitingBind(t *testing.T) {
	f := newGroupPermFixture(t, true)
	f.setPerm(t, f.alice, access.ActionRemoteControlPrivileged, true)
	sub := filepath.Join(f.h.workdir, "shared-subdir")
	require.NoError(t, os.Mkdir(sub, 0o755))
	before := f.folder(t)

	f.chat.Drain()
	// Alice, privileged, opens the custom-path prompt (starting at the group's
	// folder). The state is shared by the whole chat.
	f.chat.SendCallbackAs(f.alice, "", "bind:custom")
	f.chat.WaitText(10*time.Second).AssertContains(t, "type the path")

	// Bob may start, but not change the group's folder. The waiting state must
	// not swallow his message: it is ordinary chat for him, and the opener's
	// prompt survives for the privileged member.
	f.chat.SendTextAs(f.bob, "shared-subdir")
	f.chat.WaitText(10*time.Second).AssertContains(t, "Harness reply: shared-subdir")
	require.Equal(t, before, f.folder(t), "a start-only member did not move the group")

	// The privileged member's identical reply still completes the bind.
	f.chat.SendTextAs(f.alice, "shared-subdir")
	f.chat.WaitText(10*time.Second).AssertContains(t, sub)
	require.Equal(t, sub, f.folder(t))
}

// An approval prompt reaches the group, but only a member with approve may
// answer it: a start-only controller pressing Allow cannot decide for
// everyone, and the request stays open for the approver.
func TestTinglyGroupApprovalRequiresApprove(t *testing.T) {
	f := newGroupPermFixture(t, true)
	f.setPerm(t, f.bob, access.ActionRemoteControlApprove, false)
	bindCoordinator(t, f.h, "group project", f.chat.ChatID)

	f.chat.Drain()
	f.chat.SendTextAs(f.alice, "start worker request approval")
	var prompt *testenv.OutEvent
	for i := 0; i < 8; i++ {
		if e := f.chat.WaitText(15 * time.Second); len(e.Buttons) > 0 {
			prompt = e
			break
		}
	}
	require.NotNil(t, prompt, "the worker's approval must reach the group")
	allow, ok := prompt.ButtonByLabel("Allow")
	require.True(t, ok)

	allow.ClickAs(f.bob)
	f.chat.WaitText(10*time.Second).AssertContains(t, "approve permission")
	f.chat.ExpectNoEvent(300*time.Millisecond, tingly.EventRestate)

	allow.ClickAs(f.alice)
	f.chat.WaitRestate(prompt.MessageID, 10*time.Second).AssertContains(t, "Allowed in a chat.")
}
