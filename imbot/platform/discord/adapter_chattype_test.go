package discord

import (
	"context"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// adapterWithChannels returns an adapter whose session state knows the given
// guild channels and private channels, the way the gateway would populate it
// before events arrive.
func adapterWithChannels(t *testing.T, guildChannels []*discordgo.Channel, privateChannels []*discordgo.Channel) *Adapter {
	t.Helper()
	state := discordgo.NewState()
	if len(guildChannels) > 0 {
		require.NoError(t, state.GuildAdd(&discordgo.Guild{ID: "guild-1", Channels: guildChannels}))
	}
	for _, channel := range privateChannels {
		require.NoError(t, state.ChannelAdd(channel))
	}
	a := NewAdapter(&core.Config{Platform: core.PlatformDiscord}, nil)
	a.session = &discordgo.Session{State: state}
	return a
}

func reaction(channelID, guildID string) *discordgo.MessageReactionAdd {
	return &discordgo.MessageReactionAdd{
		MessageReaction: &discordgo.MessageReaction{
			UserID:    "user-1",
			MessageID: "msg-1",
			ChannelID: channelID,
			GuildID:   guildID,
			Emoji:     discordgo.Emoji{Name: "👍"},
		},
		Member: &discordgo.Member{User: &discordgo.User{ID: "user-1", Username: "tester"}},
	}
}

// A reaction in a guild channel must be typed Group with the channel as the
// chat target, exactly like a message there. The old code hardcoded "direct",
// which would authorize the reactor as a one-to-one peer.
func TestAdaptReaction_GroupChannelIsGroup(t *testing.T) {
	a := adapterWithChannels(t, []*discordgo.Channel{
		{ID: "chan-1", GuildID: "guild-1", Type: discordgo.ChannelTypeGuildText},
	}, nil)

	got, err := a.AdaptReaction(context.Background(), reaction("chan-1", "guild-1"))
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeGroup, got.ChatType)
	assert.True(t, got.IsGroupMessage())
	assert.False(t, got.IsDirectMessage())
	assert.Equal(t, "chan-1", got.GetReplyTarget())
	assert.Equal(t, "user-1", got.Sender.ID)
}

// A reaction in a DM keeps the one-to-one type.
func TestAdaptReaction_DirectChannelIsDirect(t *testing.T) {
	a := adapterWithChannels(t, nil, []*discordgo.Channel{
		{ID: "dm-1", Type: discordgo.ChannelTypeDM},
	})

	got, err := a.AdaptReaction(context.Background(), reaction("dm-1", ""))
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeDirect, got.ChatType)
	assert.True(t, got.IsDirectMessage())
}

// A reaction whose channel cannot be resolved and that names no guild must not
// be guessed Direct: ChatTypeUnknown makes authorization drop it instead of
// treating the reactor as a direct peer.
func TestAdaptReaction_UnknownChannelIsNotDirect(t *testing.T) {
	a := adapterWithChannels(t, nil, nil)

	got, err := a.AdaptReaction(context.Background(), reaction("chan-unknown", ""))
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeUnknown, got.ChatType)
	assert.False(t, got.IsDirectMessage())
	assert.False(t, got.IsGroupMessage())
}

// The guild id alone proves a guild chat even before channel state has synced.
func TestAdaptReaction_GuildIDWithoutChannelStateIsGroup(t *testing.T) {
	a := NewAdapter(&core.Config{Platform: core.PlatformDiscord}, nil)

	got, err := a.AdaptReaction(context.Background(), reaction("chan-1", "guild-1"))
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeGroup, got.ChatType)
}

// Regression guard: a guild message must never be typed Direct. AdaptMessage
// already used the channel lookup, but this pins the invariant next to the
// reaction path so neither can regress to the old hardcoded value.
func TestAdaptMessage_GroupChannelIsNotDirect(t *testing.T) {
	a := adapterWithChannels(t, []*discordgo.Channel{
		{ID: "chan-1", GuildID: "guild-1", Type: discordgo.ChannelTypeGuildText},
	}, nil)

	got, err := a.AdaptMessage(context.Background(), &discordgo.MessageCreate{
		Message: &discordgo.Message{
			ID:        "msg-1",
			ChannelID: "chan-1",
			GuildID:   "guild-1",
			Content:   "hello",
			Timestamp: time.Now(),
			Author:    &discordgo.User{ID: "user-1", Username: "tester"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeGroup, got.ChatType)
	assert.NotEqual(t, core.ChatTypeDirect, got.ChatType)
}

// With no channel state and no guild, a message is not guessed Direct either:
// it is Unknown and authorization refuses it. This is the fail-closed rule.
func TestAdaptMessage_UnknownChannelIsNotDirect(t *testing.T) {
	a := NewAdapter(&core.Config{Platform: core.PlatformDiscord}, nil)

	got, err := a.AdaptMessage(context.Background(), &discordgo.MessageCreate{
		Message: &discordgo.Message{
			ID:        "msg-1",
			ChannelID: "chan-1",
			Content:   "hello",
			Timestamp: time.Now(),
			Author:    &discordgo.User{ID: "user-1", Username: "tester"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, core.ChatTypeUnknown, got.ChatType)
	assert.False(t, got.IsDirectMessage())
}

// A group DM has several participants, so it is a group rather than a
// one-to-one peer.
func TestGetChatType_GroupDMIsGroup(t *testing.T) {
	a := adapterWithChannels(t, nil, []*discordgo.Channel{
		{ID: "gdm-1", Type: discordgo.ChannelTypeGroupDM},
	})
	assert.Equal(t, core.ChatTypeGroup, a.getChatType("gdm-1", ""))
}
