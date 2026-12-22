package chat

import (
	"errors"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// isPairCommand reports whether text is a (well-formed-enough) /pair invocation.
func isPairCommand(text string, group bool) bool {
	cmd, ok := imbot.ParseSlashCommand(text, group)
	return ok && (cmd.Name == "pair" || cmd.Name == "bind")
}

// isJoinCommand reports whether text is a /join invocation.
func isJoinCommand(text string, group bool) bool {
	cmd, ok := imbot.ParseSlashCommand(text, group)
	return ok && "/"+cmd.Name == cmdJoinPrimary
}

// pairingHintMessage returns the user-facing prompt sent when an unpaired
// chat tries to talk to a bot that requires pairing.
func pairingHintMessage() string {
	return msgcat.Text(msgcat.KeyAccessPairingRequired)
}

// userFacingPairError translates a bot.PairingManager error into a short, safe
// string that does not leak internal state.
func userFacingPairError(err error) string {
	switch {
	case errors.Is(err, bot.ErrPairLocked):
		return msgcat.Text(msgcat.KeyAccessPairLocked)
	case errors.Is(err, bot.ErrPairCodeExpired):
		return msgcat.Text(msgcat.KeyAccessPairExpired)
	case errors.Is(err, bot.ErrPairCodeMissing):
		return msgcat.Text(msgcat.KeyAccessPairMissing)
	case errors.Is(err, bot.ErrPairCodeMismatch):
		return msgcat.Text(msgcat.KeyAccessPairMismatch)
	default:
		return msgcat.Text(msgcat.KeyAccessPairFailed)
	}
}

// isWhitelisterPaired reports whether the operator who originally whitelisted
// the group chat is themselves paired with this bot. Required so that group
// access cannot be re-enabled by an attacker who steals the bot token.
func (h *BotHandler) isWhitelisterPaired(groupChatID, botUUID string) bool {
	if h == nil || h.chatStore == nil {
		return false
	}
	chat, err := h.chatStore.GetChat(groupChatID)
	if err != nil || chat == nil || chat.WhitelistedBy == "" {
		return false
	}
	owners, err := h.chatStore.ListChatsByOwner(chat.WhitelistedBy, chat.Platform)
	if err != nil {
		return false
	}
	for _, c := range owners {
		if c == nil {
			continue
		}
		if c.IsPaired && c.PairedBotUUID == botUUID {
			return true
		}
	}
	return false
}

// VerifyAndPair runs the pairing-code check and, on success, persists the
// binding in the chat store. It is invoked by the /pair command handler.
func (h *BotHandler) VerifyAndPair(botUUID, chatID, senderID, platform, code string) error {
	if h == nil {
		return errors.New(msgcat.Text(msgcat.KeyAccessPairFailed))
	}
	if h.pairing == nil {
		return errors.New(msgcat.Text(msgcat.KeyAccessPairDisabled))
	}
	if err := h.pairing.Verify(botUUID, code); err != nil {
		logrus.WithFields(logrus.Fields{
			"action":   "imbot.pair.fail",
			"user_id":  senderID,
			"bot_uuid": botUUID,
			"chat_id":  chatID,
			"platform": platform,
			"reason":   err.Error(),
		}).Warn("verify failed")
		return errors.New(userFacingPairError(err))
	}
	if err := h.chatStore.SetPaired(chatID, platform, botUUID, senderID); err != nil {
		return err
	}
	logrus.WithFields(logrus.Fields{
		"action":   "imbot.pair.success",
		"user_id":  senderID,
		"bot_uuid": botUUID,
		"chat_id":  chatID,
		"platform": platform,
	}).Info("chat paired")
	return nil
}
