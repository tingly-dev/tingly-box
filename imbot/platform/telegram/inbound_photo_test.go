package telegram

import (
	"context"
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// A photo arrives in several sizes of one picture: it is one attachment, the
// largest, not one file per size.
func TestInboundPhotoIsOneAttachmentAtTheLargestSize(t *testing.T) {
	msg, err := NewAdapter(&core.Config{}, nil).AdaptMessage(context.Background(), &models.Message{
		ID: 1, Chat: models.Chat{ID: 42, Type: "private"}, From: &models.User{ID: 7},
		Caption: "what is this",
		Photo: []models.PhotoSize{
			{FileID: "small", Width: 90}, {FileID: "medium", Width: 320}, {FileID: "large", Width: 1280},
		},
	})
	require.NoError(t, err)
	mc, ok := msg.Content.(*core.MediaContent)
	require.True(t, ok, "%#v", msg.Content)
	require.Len(t, mc.Media, 1)
	require.Equal(t, "tgfile://large", mc.Media[0].URL)
	require.Equal(t, "what is this", mc.Caption)
}
