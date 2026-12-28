package weixin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/types"
	"github.com/tingly-dev/weixin/v2/wechat"
)

const (
	// pollFailureThreshold is how many failed getupdates in a row put the
	// failure in the bot status and send an error event. One reset is
	// routine on a long-poll; three in a row (about 7s of retries) is not.
	pollFailureThreshold = 3
	// pollErrorPrefix starts the status error a polling outage sets.
	pollErrorPrefix = "cannot reach Weixin:"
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
		since, _ := e.Payload["since"].(time.Time)
		// One failed poll is routine on a long-poll; it is an error once it
		// reaches the threshold.
		logf := b.Logger().Warn
		if attempt >= pollFailureThreshold {
			logf = b.Logger().Error
		}
		logf("Failed to get updates (failure %d in a row, retrying in %v): %s",
			attempt, time.Duration(delayMs)*time.Millisecond, cause)
		if attempt >= pollFailureThreshold {
			msg := fmt.Sprintf("%s %d failed polls since %s, retrying: %s",
				pollErrorPrefix, attempt, since.Format(time.RFC3339), cause)
			b.SetError(errors.New(msg))
			if attempt == pollFailureThreshold {
				b.EmitError(core.NewBotError(core.ErrConnectionFailed, msg, true))
			}
		}

	case wechat.EventReconnected:
		attempts, _ := e.Payload["attempts"].(int)
		downtimeMs, _ := e.Payload["downtime_ms"].(int64)
		// Clear only our own error, not one another path recorded meanwhile.
		if strings.HasPrefix(b.Status().Error, pollErrorPrefix) {
			b.ClearError()
		}
		b.Logger().Info("Weixin polling recovered after %d failed polls (%v)",
			attempts, (time.Duration(downtimeMs) * time.Millisecond).Round(time.Second))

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
