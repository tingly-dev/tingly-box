package weixin

import (
	"context"
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/types"
	"github.com/tingly-dev/weixin/v2/wechat"
)

// sdkEventHandler maps what wechat.WechatBot.Run reports onto the bot, the
// way the WeCom bot handles its SDK: the SDK owns the long-poll (backoff,
// sync buffer, session pause, context tokens), the bot owns its status.
// Run calls it from one goroutine, one call at a time.
type sdkEventHandler struct {
	bot *Bot
}

func (h *sdkEventHandler) OnMessage(_ context.Context, msg *types.Message) error {
	defer h.bot.RecoverCallback("message")
	if msg != nil {
		h.bot.Logger().Info("Handling message: ID=%s, From=%s, To=%s, Text=%s", msg.MessageID, msg.From, msg.To, msg.Text)
	}
	h.bot.handleMessage(msg)
	return nil
}

func (h *sdkEventHandler) OnReaction(context.Context, *types.Reaction) error { return nil }
func (h *sdkEventHandler) OnEdit(context.Context, *types.Message) error      { return nil }

func (h *sdkEventHandler) OnError(_ context.Context, err error) {
	h.bot.Logger().Error("Weixin SDK error: %v", err)
}

func (h *sdkEventHandler) OnEvent(_ context.Context, e *types.Event) {
	defer h.bot.RecoverCallback("event")
	if e == nil {
		return
	}
	b := h.bot
	switch e.EventType {
	case wechat.EventReconnecting:
		attempt, _ := e.Payload["attempt"].(int)
		delayMs, _ := e.Payload["delay_ms"].(int64)
		cause, _ := e.Payload["error"].(string)
		b.ReportReconnecting(attempt, time.Duration(delayMs)*time.Millisecond, cause)

	case wechat.EventReconnected:
		attempts, _ := e.Payload["attempts"].(int)
		b.ReportReconnected(attempts)

	case wechat.EventSessionPaused:
		until, _ := e.Payload["until"].(time.Time)
		b.MarkPaused("session expired", until)
		b.Logger().Error("Weixin session expired: account=%s, retrying at %s", b.accountID, until.Format(time.RFC3339))
		b.EmitError(core.NewAuthFailedError(core.PlatformWeixin,
			fmt.Sprintf("session expired, retrying at %s", until.Format(time.RFC3339)), nil))

	case wechat.EventSessionResumed:
		b.ClearPause()
		b.Logger().Info("Weixin session pause over, polling again: account=%s", b.accountID)

	default:
		b.Logger().Info("Weixin event: type=%s", e.EventType)
	}
}
