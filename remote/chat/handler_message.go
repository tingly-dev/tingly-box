package chat

import (
	"context"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

func (h *BotHandler) HandleMessage(msg imbot.Message, platform imbot.Platform, botUUID string) {
	b := h.manager.GetBot(botUUID, platform)
	if b == nil {
		logrus.WithFields(logrus.Fields{"bot_uuid": botUUID, "platform": string(platform), "message_id": msg.ID}).
			Warn("dropping inbound message: its bot is no longer running")
		return
	}
	chatID := msg.GetReplyTarget()
	if chatID == "" {
		logrus.WithFields(logrus.Fields{"bot_uuid": botUUID, "platform": string(platform), "message_id": msg.ID}).
			Warn("dropping inbound message: no chat to reply to")
		return
	}

	// Blocklist gate: a disabled chat's traffic — messages AND button
	// callbacks — is dropped before any handler runs. Silently: replying
	// would give a blocked party a probe signal and generate outbound
	// traffic for exactly the chats disable exists to stop.
	//
	// This check is duplicated in bot/manager.go's disabledChatGate on
	// purpose: that gate runs at the host level, ahead of every consumer
	// (including promptReplyRouter), and is what stops a disabled chat with a
	// pending permission prompt from being answered in managed mode. This
	// copy is the host-less path (the test harness — see
	// chat.BootForTest), which never enters manager.go's dispatch
	// chain. Two paths into the handler → two gates; see the spec
	// (bot-chat-lifecycle-collapse §3b).
	if h.chatStore.IsChatDisabled(chatID) {
		logrus.Debugf("chat %s is disabled, dropping message", chatID)
		return
	}

	// An action firing (a button press) dispatches on its payload, not on
	// message text.
	if msg.IsCallback() {
		h.handleCallbackQuery(b, botUUID, chatID, msg)
		return
	}

	// Build the per-message context once, ahead of the access gates and every
	// handler below — a cheap struct literal with no side effects.
	hCtx := HandlerContext{
		Bot:       b,
		BotUUID:   botUUID,
		ChatID:    chatID,
		SenderID:  msg.Sender.ID,
		MessageID: msg.ID,
		Platform:  platform,
		Message:   msg,
		Group:     msg.IsGroupMessage(),
	}

	// Access gates: pairing for a DM or the legacy whitelist for a group.
	// handleInboundGate returns
	// true when the message is rejected — a rejection reply was already sent
	// (or, for the disabled case above, silently dropped).
	if h.handleInboundGate(hCtx) {
		return
	}

	// Without Projects a chat has access only: pairing and /join (and the
	// notifications the host sends).
	text := hCtx.Text()
	group := msg.IsGroupMessage()
	if !h.projectsOn() {
		if isPairCommand(text, group) || isJoinCommand(text, group) {
			h.dispatchAccessCommand(hCtx, text)
			return
		}
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectsOff))
		return
	}
	cmd, isCommand := imbot.ParseSlashCommand(text, group)
	// /mute only unbinds the chat: do not first adopt an unbound chat into a
	// folder (creating one) only to delete the binding right after.
	if !(msg.IsTextContent() && isMuteCommand(cmd, isCommand)) {
		h.adoptChat(hCtx)
	}

	// Files go to the chat's session as attachments, with their caption.
	if msg.IsMediaContent() {
		mc, _ := msg.Content.(*imbot.MediaContent)
		h.routeMediaToProject(hCtx, mc)
		return
	}
	if !msg.IsTextContent() {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatUnsupportedContent))
		return
	}
	if text == "" {
		logrus.WithFields(logrus.Fields{"bot_uuid": botUUID, "platform": string(platform), "chat_id": chatID, "message_id": msg.ID}).
			Debug("ignoring inbound message: empty text")
		return
	}

	// A chat typing a path for the directory browser. In a group the waiting
	// state belongs to everyone, so a member who could not complete the bind
	// keeps talking normally instead of having every message swallowed by a
	// prompt someone else opened.
	if h.directoryBrowser.IsWaitingInput(hCtx.ChatID) && !isCommand && (!hCtx.Group || h.privilegedAllowed(hCtx)) {
		h.handleCustomPathInput(hCtx)
		return
	}

	// Commands: Projects runs the session ones; /cd, /dir, /help and access
	// are the registry's; nothing else is a command. The old agent words
	// ("@cc fix it", "/tb hi") are not commands: they go on as messages.
	if isCommand && stripAgentPrefix(cmd.Text()) == cmd.Text() {
		if isPairCommand(text, group) || isJoinCommand(text, group) {
			h.dispatchAccessCommand(hCtx, text)
			return
		}
		h.reactReceived(hCtx)
		if name, arg, ok := projectCommand(text, group); ok {
			h.runProjectCommand(hCtx, name, arg)
			return
		}
		if !h.handleSlashCommand(hCtx, text) {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatUnknownCommand, cmd.Name))
		}
		return
	}

	h.reactReceived(hCtx)
	h.routeToProject(hCtx, text)
}

// dispatchAccessCommand waits until pairing succeeds before acknowledging an
// unpaired DM. Already-authorized chats receive the usual immediate reaction.
func (h *BotHandler) dispatchAccessCommand(hCtx HandlerContext, text string) {
	unpaired := hCtx.IsDirect() && h.botSetting.IsRequirePairing() &&
		!h.chatStore.IsChatPaired(hCtx.ChatID, hCtx.BotUUID)
	if !unpaired {
		h.reactReceived(hCtx)
	}
	h.handleSlashCommand(hCtx, text)
	if unpaired && h.chatStore.IsChatPaired(hCtx.ChatID, hCtx.BotUUID) {
		h.reactReceived(hCtx)
	}
}

// handleInboundGate runs the message-shape-specific compatibility gate before
// a non-callback message reaches the handler: pairing for a direct message or
// the legacy whitelist for a group. Target capability access is enforced by
// the host authorization gate; ChatIDLock is deliberately not consulted here
// because explicit DirectChat/Group access is the sole authorization source.
// For the same reason the whitelist applies only without that gate (the
// host-less harness): under the access model a group is enabled by its
// Group policy and GroupActors, not by /join.
// Returns true when the message is rejected (a
// rejection reply was already sent).
//
// DM and group are two explicit branches rather than one flat gate list
// because their semantics genuinely differ: the pairing gate lets an unpaired
// chat fall through to the /pair handler (so a chat can still pair itself),
// while the whitelist gate does not — collapsing both into one uniform
// func(ctx) bool would either drop the /pair escape hatch or fake it with a
// side channel. See the spec (bot-chat-lifecycle-collapse §3a).
func (h *BotHandler) handleInboundGate(hCtx HandlerContext) bool {
	msg := hCtx.Message
	switch {
	case msg.IsDirectMessage():
		logrus.Infof("Chat ID: %s", hCtx.ChatID)
		return h.handlePairingGate(hCtx)
	case msg.IsGroupMessage():
		logrus.Infof("Group chat ID: %s", hCtx.ChatID)
		if h.accessGated() {
			// The host's authorization gate already admitted this group and
			// this member under the access model (Remote > Who can control
			// this bot), which never writes the legacy whitelist. Checking
			// it here rejected every group the owner enabled on the Web.
			return false
		}
		return h.handleWhitelistGate(hCtx)
	default:
		logrus.Errorf("Unsupported message from upstream: %v", msg)
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatUnsupportedUpstream, msg.ChatType, hCtx.ChatID))
		return true
	}
}

// handlePairingGate enforces pairing for a direct message: when
// RequirePairing is on, only paired chats reach the regular handlers — but an
// unpaired chat may still send /pair, which falls through to the bind handler
// that verifies the code. Returns true when the message is rejected (a
// pairing hint was sent).
func (h *BotHandler) handlePairingGate(hCtx HandlerContext) bool {
	if !h.botSetting.IsRequirePairing() {
		return false
	}
	if h.chatStore.IsChatPaired(hCtx.ChatID, hCtx.BotUUID) {
		return false
	}
	if isPairCommand(hCtx.Text(), false) {
		// Fall through so the /pair handler can verify the code.
		return false
	}
	logrus.WithFields(logrus.Fields{
		"action":   "imbot.pair.unpaired_message",
		"user_id":  hCtx.Message.Sender.ID,
		"bot_uuid": hCtx.BotUUID,
		"chat_id":  hCtx.ChatID,
		"platform": string(hCtx.Platform),
	}).Warn("rejected unpaired direct message")
	h.SendText(hCtx, pairingHintMessage())
	return true
}

// handleWhitelistGate enforces the group whitelist: a group must be
// whitelisted, and (when pairing is required) whitelisted by an operator who
// is themselves paired in DM. Returns true when the message is rejected (a
// hint was sent).
func (h *BotHandler) handleWhitelistGate(hCtx HandlerContext) bool {
	if !h.chatStore.IsWhitelisted(hCtx.ChatID) {
		logrus.WithFields(logrus.Fields{
			"action":      "imbot.group.not_whitelisted",
			"bot_uuid":    hCtx.BotUUID,
			"platform":    string(hCtx.Platform),
			"chat_id":     hCtx.ChatID,
			"whitelisted": h.whitelistedGroups(hCtx.Platform),
		}).Warn("rejected group message: the group is not in the legacy whitelist and the bot has no access policy")
		if hCtx.Platform == imbot.PlatformTelegram {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyAccessGroupNotEnabledJoin, cmdJoinPrimary, hCtx.ChatID))
		} else {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyAccessGroupNotEnabledWeb))
		}
		return true
	}
	if h.botSetting.IsRequirePairing() && !h.isWhitelisterPaired(hCtx.ChatID, hCtx.BotUUID) {
		logrus.WithFields(logrus.Fields{
			"action":   "imbot.pair.unpaired_message",
			"user_id":  hCtx.Message.Sender.ID,
			"bot_uuid": hCtx.BotUUID,
			"chat_id":  hCtx.ChatID,
			"platform": string(hCtx.Platform),
		}).Warn("rejected group whitelisted by unpaired operator")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyAccessGroupOperatorUnpaired))
		return true
	}
	return false
}

// accessGated reports whether the host runs its access-model authorization
// gate ahead of this handler. The host installs that gate and the start
// checker together (bot.Manager, when it has an access store and authorizer),
// so a handler with a start checker has had every inbound message authorized
// already; the host-less harness has neither and keeps the legacy gates.
func (h *BotHandler) accessGated() bool {
	return h.startAllowed != nil
}

// whitelistedGroups lists the chat ids the legacy whitelist holds for a
// platform, for the rejection log: comparing it with the rejected id shows a
// format or key mismatch at a glance.
func (h *BotHandler) whitelistedGroups(platform imbot.Platform) []string {
	chats, err := h.chatStore.ListChats(string(platform), false)
	if err != nil {
		return nil
	}
	ids := []string{}
	for _, c := range chats {
		if c != nil && c.IsWhitelisted {
			ids = append(ids, c.ChatID)
		}
	}
	return ids
}

// reactReceived marks the user's message as taken.
func (h *BotHandler) reactReceived(hCtx HandlerContext) {
	if hCtx.MessageID == "" {
		return
	}
	emoji := imbot.ResolveReaction(hCtx.Platform, imbot.ReactionToken(imbot.ReactionReceived))
	if err := hCtx.Bot.React(context.Background(), hCtx.MessageID, emoji); err != nil {
		logrus.WithError(err).WithField("messageID", hCtx.MessageID).Warn("React received failed")
	}
}

// BuildCustomPathPrompt returns the text for custom path input prompt
func BuildCustomPathPrompt() string {
	return msgcat.Text(msgcat.KeyFoldersCustomPrompt)
}
