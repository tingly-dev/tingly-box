package discord

import (
	"context"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// A file sent with text arrives as the file with the text as its caption,
// not as the text alone.
func TestAttachmentWithTextKeepsTheFile(t *testing.T) {
	a := NewAdapter(&core.Config{Platform: core.PlatformDiscord}, nil)
	got, err := a.AdaptMessage(context.Background(), &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "m1", ChannelID: "c1", Content: "see the log", Timestamp: time.Now(),
		Author:      &discordgo.User{ID: "u1"},
		Attachments: []*discordgo.MessageAttachment{{URL: "https://cdn.discordapp.com/a/log.txt", Filename: "log.txt", ContentType: "text/plain; charset=utf-8"}},
	}})
	require.NoError(t, err)
	mc, ok := got.Content.(*core.MediaContent)
	require.True(t, ok, "%#v", got.Content)
	require.Equal(t, "see the log", mc.Caption)
	require.Equal(t, "log.txt", mc.Media[0].Filename)
}
