package bot

import (
	"context"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/ask"
	"github.com/tingly-dev/tingly-box/remote/channel/imchannel"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// disabledChatGate builds the bot-host-level inbound handler that drops all
// traffic from a disabled chat before any other handler — including
// promptReplyRouter — gets a chance to claim it. It must run first: a
// disabled chat with an outstanding permission prompt would otherwise have
// its "perm" callback or text answer claimed by promptReplyRouter, which sits
// ahead of the per-consumer blocklist check in chat.HandleMessage and
// would generate exactly the outbound reply disable exists to suppress.
// Silently: replying would give a blocked party a probe signal.
//
// This is the managed-mode gate. chat.HandleMessage keeps its own copy
// of the IsChatDisabled check for the standalone / host-less path (CLI + test
// harness), which never enters this dispatch chain — two paths into the
// handler, two gates. See the spec (bot-chat-lifecycle-collapse §3b).
func DisabledChatGate(chatStore ChatStoreInterface) OnMessage {
	return func(msg imbot.Message, platform imbot.Platform, botUUID string) bool {
		chatID := msg.GetReplyTarget()
		if chatID == "" || chatStore == nil {
			return false
		}
		if chatStore.IsChatDisabled(chatID) {
			logrus.WithFields(logrus.Fields{"bot_uuid": botUUID, "platform": string(platform), "chat_id": chatID}).
				Info("dropping inbound message: the chat is disabled")
			return true
		}
		return false
	}
}

// promptReplyRouter builds the bot-host-level inbound handler that routes the
// user's answers back to the bot's shared channel prompter. The host runs it
// after disabledChatGate and before any consumer: the "perm" callback
// namespace and pending-answer texts belong entirely to the one prompter, so
// an unknown "perm" request ID is claimed and reported as expired rather than
// falling through.
func promptReplyRouter(mgr *imbot.Manager, prompter *imchannel.IMPrompter) OnMessage {
	return func(msg imbot.Message, platform imbot.Platform, botUUID string) bool {
		chatID := msg.GetReplyTarget()
		if chatID == "" {
			return false
		}

		send := func(text string) {
			bot := mgr.GetBot(botUUID, platform)
			if bot == nil {
				return
			}
			opts := &imbot.SendMessageOptions{
				Text:      text,
				ParseMode: imbot.ParseModeMarkdown,
			}
			ForwardReplyContext(opts, msg)
			_, _ = bot.SendMessage(context.Background(), chatID, opts)
		}

		if msg.IsCallback() {
			if msg.Payload.Name() != "perm" {
				return false
			}
			return HandlePromptCallback(prompter, send, msg.Sender.ID, msg.Payload, true)
		}

		if !msg.IsTextContent() {
			return false
		}
		// Trimmed for parity with HandlerContext.Text(), which the standalone
		// BotHandler path feeds into the same helper.
		text := strings.TrimSpace(msg.GetText())
		if text == "" {
			return false
		}
		return HandlePromptTextReply(prompter, send, chatID, msg.Sender.ID, text, ReplyToMessageID(msg))
	}
}

// ReplyToMessageID extracts the ID of the message an inbound message is a
// native platform reply to, when the platform's adapter captured one:
// Telegram (message.ReplyToMessage), Discord (Message.MessageReference —
// not Message.Reference(), which always echoes the message's own ID),
// Feishu/Lark (event parent_id), Slack (thread_ts — the thread root, which
// is the prompt's own message ID as long as nothing else replied in that
// thread first), Weixin/WeCom (ReplyToID), WhatsApp (messages[].context.id).
// Returns "" when the platform has no such concept (DingTalk today — see
// .design/imbot-output.md §8) or the message isn't a reply.
func ReplyToMessageID(msg imbot.Message) string {
	if msg.ThreadContext == nil {
		return ""
	}
	return msg.ThreadContext.ParentMessageID
}

// This file is the reply-routing mechanism for IMPrompter-backed prompts:
// inline-keyboard "perm" callbacks and plain-text answers. The bot host runs
// promptReplyRouter against the bot's shared channel prompter ahead of every
// consumer, so replies resolve no matter which purposes are mounted; the
// remote-agent BotHandler keeps its own delegating paths for the standalone
// (host-less) mode used by the CLI and the test harness.

// HandlePromptCallback routes one "perm" callback payload (segment 0 ==
// "perm") to the prompter's pending request. send delivers user-facing
// feedback to the originating chat.
//
// claimUnknown controls who answers for an expired/foreign request ID: the
// terminal consumer (remote agent) passes true and tells the user the request
// expired; a first-in-line consumer (channel) passes false so the callback
// falls through to the next consumer, which may own the request.
func HandlePromptCallback(prompter *imchannel.IMPrompter, send func(string), senderID string, payload imbot.Payload, claimUnknown bool) bool {
	subAction := payload.Arg(1)
	requestID := payload.Arg(2)
	if subAction == "" || requestID == "" {
		logrus.WithField("payload", payload).Warn("Invalid permission callback data")
		return claimUnknown
	}

	// Check if the request exists
	pendingReq, exists := prompter.GetPendingRequest(requestID)
	if !exists {
		if !claimUnknown {
			return false
		}
		logrus.WithField("request_id", requestID).Warn("Permission request not found or expired")
		send(msgcat.Text(msgcat.KeyPromptExpired))
		return true
	}

	switch subAction {
	case "noop":
		// Label-only button (e.g., question header), do nothing
		return true

	case "option":
		// Handle multi-option selection (e.g., AskUserQuestion)
		// Payload segments: perm, option, reqID, qIdx, optIdx
		qIdxStr := payload.Arg(3)
		optIdxStr := payload.Arg(4)
		if qIdxStr == "" || optIdxStr == "" {
			logrus.WithField("payload", payload).Warn("Invalid option callback data")
			return true
		}

		// Resolve question text and option label from the pending request
		var questionText, optionLabel string
		if questions, ok := pendingReq.Input["questions"].([]interface{}); ok {
			var qIdx int
			if _, err := fmt.Sscanf(qIdxStr, "%d", &qIdx); err == nil && qIdx >= 0 && qIdx < len(questions) {
				if question, ok := questions[qIdx].(map[string]interface{}); ok {
					questionText, _ = question["question"].(string)
					if options, ok := question["options"].([]interface{}); ok {
						var optIdx int
						if _, err := fmt.Sscanf(optIdxStr, "%d", &optIdx); err == nil && optIdx >= 0 && optIdx < len(options) {
							if option, ok := options[optIdx].(map[string]interface{}); ok {
								optionLabel, _ = option["label"].(string)
							}
						}
					}
				}
			}
		}
		if questionText == "" || optionLabel == "" {
			logrus.WithField("payload", payload).Warn("Could not resolve question or option from callback data")
			send(msgcat.Text(msgcat.KeyPromptSelectionFailed))
			return true
		}

		done, err := prompter.SubmitPartialAnswer(requestID, questionText, optionLabel)
		if err != nil {
			logrus.WithError(err).WithField("request_id", requestID).Error("Failed to submit partial answer")
			send(msgcat.Text(msgcat.KeyPromptOptionFailed, err))
			return true
		}

		logrus.WithFields(logrus.Fields{
			"request_id":   requestID,
			"tool_name":    pendingReq.ToolName,
			"question":     questionText,
			"option_label": optionLabel,
			"user_id":      senderID,
		}).Info("User selected option")

		// Intermediate progress on a multi-question flow has no other
		// feedback surface, so it still gets its own message. Once every
		// question is answered, SubmitPartialAnswer resolves the request and
		// IMPrompter.Prompt's own response handling (editPromptToResult)
		// shows the final result — sending anything here too would
		// duplicate it.
		if !done {
			send(msgcat.Text(msgcat.KeyPromptOptionProgress, questionText, optionLabel))
		}
		return true

	default:
		// Look up permission action from shared config
		permOpt := ask.FindPermissionByAction(subAction)
		if permOpt == nil {
			logrus.WithField("action", subAction).Warn("Unknown permission action")
			return true
		}

		if err := prompter.SubmitDecision(requestID, permOpt.Approved, permOpt.Remember, permOpt.Label); err != nil {
			logrus.WithError(err).WithField("request_id", requestID).Error("Failed to submit permission decision")
			send(msgcat.Text(msgcat.KeyPromptPermissionFailed, err))
			return true
		}
		logrus.WithFields(logrus.Fields{
			"request_id": requestID,
			"tool_name":  pendingReq.ToolName,
			"action":     subAction,
			"user_id":    senderID,
		}).Info("User responded to permission request")
		// IMPrompter.Prompt's own response handling (editPromptToResult)
		// already shows the result — either by restating the original
		// prompt message or, on platforms that cannot restate, sending a
		// fallback message. Sending feedback here too would duplicate it on
		// every platform.
		return true
	}
}

// SelectPendingRequest picks which of a chat's pending requests (already
// ordered by GetPendingRequestsForChat's Source/recency tie-break) an
// inbound text reply answers.
//
// A native platform reply-to that matches a pending request's MessageID is
// authoritative — a real match, not a guess — so it's checked first and
// wins outright when present. Otherwise falls back to pendingReqs[0], the
// tie-break's best guess: see GetPendingRequestsForChat's doc comment and
// .design/imbot-output.md §8 for why that's a heuristic, not a guarantee.
// pendingReqs must be non-empty.
func SelectPendingRequest(pendingReqs []ask.Request, replyToID string) ask.Request {
	if replyToID != "" {
		for _, req := range pendingReqs {
			if req.MessageID == replyToID {
				return req
			}
		}
	}
	return pendingReqs[0]
}

// HandlePromptTextReply routes a plain-text reply to the prompter's most
// recent pending request for chatID. Returns false when nothing is pending in
// that chat or the text is not a recognizable answer, so the caller can hand
// the message to other handlers.
// replyToID is the message ID the inbound text is a native platform reply
// to (from ReplyToMessageID), or "" when the platform has no such concept
// or the message isn't a reply.
func HandlePromptTextReply(prompter *imchannel.IMPrompter, send func(string), chatID, senderID, input, replyToID string) bool {
	// Check if there are pending permission requests for this chat
	pendingReqs := prompter.GetPendingRequestsForChat(chatID)
	if len(pendingReqs) == 0 {
		return false
	}

	// Never consume handoff commands (@cc, @tb, @mock, /cc, /tb, /mock) as permission responses
	trimmed := strings.TrimSpace(input)
	if strings.HasPrefix(trimmed, "@cc") || strings.HasPrefix(trimmed, "@tb") || strings.HasPrefix(trimmed, "@mock") ||
		strings.HasPrefix(trimmed, "/cc") || strings.HasPrefix(trimmed, "/tb") || strings.HasPrefix(trimmed, "/mock") {
		return false
	}

	latestReq := SelectPendingRequest(pendingReqs, replyToID)

	// For AskUserQuestion, try to parse as option selection first
	if latestReq.ToolName == "AskUserQuestion" {
		// Try to submit as a text selection
		if err := prompter.SubmitUserResponse(latestReq.ID, ask.Response{
			Type: "text",
			Data: input,
		}); err == nil {
			logrus.WithFields(logrus.Fields{
				"request_id": latestReq.ID,
				"tool_name":  latestReq.ToolName,
				"user_id":    senderID,
				"selection":  input,
			}).Info("User selected option via text")
			// IMPrompter.Prompt's own response handling (editPromptToResult)
			// already shows the result; sending feedback here too would
			// duplicate it.
			return true
		}
	}

	// Try to parse the text as a standard permission response
	approved, remember, isValid := ask.ParseTextResponse(input)
	if !isValid {
		// Not a valid permission response, let other handlers process it
		return false
	}

	// Submit the decision
	if err := prompter.SubmitDecision(latestReq.ID, approved, remember, ""); err != nil {
		logrus.WithError(err).WithField("request_id", latestReq.ID).Error("Failed to submit permission decision")
		send(msgcat.Text(msgcat.KeyPromptPermissionFailed, err))
		return true
	}

	logrus.WithFields(logrus.Fields{
		"request_id": latestReq.ID,
		"tool_name":  latestReq.ToolName,
		"user_id":    senderID,
		"approved":   approved,
		"remember":   remember,
	}).Info("User responded to permission request via text")

	// IMPrompter.Prompt's own response handling (editPromptToResult) already
	// shows the result — either by restating the original prompt message or,
	// on platforms that cannot restate, sending a fallback message. Sending
	// feedback here too would duplicate it on every platform.

	return true
}

// ForwardReplyContext copies the inbound message's reply-context token onto
// outbound options. Weixin and WeCom tie each reply to the inbound message it
// answers, and drop or misattribute a reply that arrives without the token.
//
// TODO(phase-4): this should not be the caller's job at all — the bot knows
// which inbound message it is answering.
func ForwardReplyContext(opts *imbot.SendMessageOptions, inbound imbot.Message) {
	if inbound.Metadata == nil {
		return
	}
	token, _ := inbound.Metadata["context_token"].(string)
	if token == "" {
		return
	}
	if opts.Metadata == nil {
		opts.Metadata = make(map[string]interface{})
	}
	opts.Metadata["context_token"] = token
}

// persistWeixinContextToken is an inbound handler that saves the WeChat
// reply-context token onto the chat row, so a later proactive notification can
// replay a valid context (and survive bot restarts). It mirrors
// ForwardReplyContext, but persists instead of forwarding, and only acts for
// WeChat — other platforms have no context_token. It never claims the message
// (returns false) so the rest of the handler chain runs unchanged.
func persistWeixinContextToken(chatStore ChatStoreInterface) OnMessage {
	return func(msg imbot.Message, platform imbot.Platform, botUUID string) bool {
		if platform != imbot.PlatformWeixin {
			return false
		}
		token, _ := msg.Metadata["context_token"].(string)
		if token == "" {
			return false
		}
		target := msg.GetReplyTarget()
		if target == "" || chatStore == nil {
			return false
		}
		// A chat that reaches Projects through its DirectChat may have no chat
		// row yet, and UpdateChat skips a missing row without an error: create
		// it first, or the token is never kept.
		if _, err := chatStore.GetOrCreateChat(target, string(platform)); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"bot_uuid": botUUID,
				"target":   target,
			}).Warn("Failed to persist weixin context token")
			return false
		}
		if err := chatStore.UpdateChat(target, func(c *Chat) {
			c.ContextToken = token
		}); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"bot_uuid": botUUID,
				"target":   target,
			}).Warn("Failed to persist weixin context token")
		}
		return false
	}
}
