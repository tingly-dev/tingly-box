package bot

import (
	"context"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/commands"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

type AccessStore interface {
	access.FactSource
	GetCapability(context.Context, string, access.CapabilityName) (access.BotCapability, bool, error)
	DiscoverDirectChat(context.Context, string, string, string) (access.DirectChat, error)
	GetDirectChat(context.Context, string, string) (access.DirectChat, bool, error)
	PairDirectChat(context.Context, string, string, string) error
	DiscoverGroup(context.Context, string, string, string, string) (access.Group, error)
	UpsertActor(context.Context, access.Actor) (access.Actor, error)
	AddGroupActor(ctx context.Context, botUUID, groupID, externalActorID, displayName, label string) (access.Actor, error)
}

func isPairingBootstrap(msg imbot.Message) bool {
	if !msg.IsDirectMessage() || !msg.IsTextContent() {
		return false
	}
	cmd, ok := imbot.ParseSlashCommand(msg.GetText(), false)
	return ok && (cmd.Name == "pair" || cmd.Name == "bind")
}

// ParseListNumber reads "2" from a command's argument: the number of an entry
// in the list the chat was last shown (/dir, /project). ok is false for
// anything else, and the argument is then a path. The gate and the command
// handlers share this, so what the gate lets through as "pick from the list" is
// exactly what the handler treats as a pick.
func ParseListNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
		if n > 1<<20 {
			return 0, false
		}
	}
	if n < 1 {
		return 0, false
	}
	return n, true
}

// pickerAction is what choosing among the folders and projects the operator
// registered needs: start in a direct chat, privileged in a group, where every
// member shares the one working folder. Naming a free path (/cd, /dir <path>)
// or browsing the filesystem always needs privileged.
func pickerAction(group bool) access.ActionName {
	if group {
		return access.ActionRemoteControlPrivileged
	}
	return access.ActionRemoteControlStart
}

// commandAction is the action a folder or project command needs, or "" for any
// other command.
func commandAction(cmd imbot.SlashCommand, group bool) access.ActionName {
	switch commands.Canonical(cmd.Name) {
	case "cd":
		return access.ActionRemoteControlPrivileged
	case "dir":
		if _, isNumber := ParseListNumber(cmd.Args); isNumber || cmd.Args == "" {
			return pickerAction(group)
		}
		return access.ActionRemoteControlPrivileged
	case "project", "mute":
		// Both change where the chat points, for everyone in a group: start in
		// a direct chat, privileged in a group.
		return pickerAction(group)
	case "yolo":
		// /yolo turns off tool approvals for the session every member shares.
		// In a group that is a high-risk action; a direct chat's own peer may
		// run its session as it likes.
		return pickerAction(group)
	case "new", "clear", "session":
		// These move the chat to a new or another thread, which in a group is
		// a binding change every member shares. In a direct chat they stay
		// the peer's own session management.
		return pickerAction(group)
	}
	return ""
}

// buttonAction is the same for buttons: the folder list and the menu's project
// button are pickers, the directory browser is not.
func buttonAction(payload imbot.Payload, group bool) access.ActionName {
	name := payload.Name()
	if name == "action" { // a menu button: action:<name>
		name = payload.Arg(1)
	}
	switch name {
	case "bind":
		return access.ActionRemoteControlPrivileged
	case "project":
		return pickerAction(group)
	}
	return ""
}

func inboundAction(msg imbot.Message, pendingCapability access.CapabilityName, pendingAction access.ActionName) (access.CapabilityName, access.ActionName) {
	group := msg.IsGroupMessage()
	// Folder and project navigation is decided before a pending approval, so
	// an approval prompt waiting in the chat never turns /cd into an approve.
	if msg.IsCallback() {
		if action := buttonAction(msg.Payload, group); action != "" {
			return access.CapabilityRemoteControl, action
		}
	}
	if msg.IsMediaContent() {
		return access.CapabilityRemoteControl, access.ActionRemoteControlPrivileged
	}
	if cmd, ok := imbot.ParseSlashCommand(msg.GetText(), group); ok {
		if action := commandAction(cmd, group); action != "" {
			return access.CapabilityRemoteControl, action
		}
	}
	// A Projects/Claude approval button or an ordinary reply to a pending
	// approval uses the approval action rather than the session-start action.
	if msg.IsCallback() && (msg.Payload.Name() == "perm" || msg.Payload.Name() == "pj") || pendingAction != "" {
		if pendingCapability == "" {
			pendingCapability = access.CapabilityRemoteControl
		}
		if pendingAction == "" {
			pendingAction = access.ActionRemoteControlApprove
		}
		return pendingCapability, pendingAction
	}
	return access.CapabilityRemoteControl, access.ActionRemoteControlStart
}

// authorizationGate is the one production inbound seam for text, callbacks,
// and files. A denied message is claimed here and cannot reach a Capability.
// AuthorizationGate builds the inbound authorization seam. notifyDenied, when
// non-nil, is invoked with the denied action for denials that must not be
// silent:
//   - a message answering this bot's own pending prompt (pendingForChat
//     reported a pending action for the chat): the bot itself posted the
//     prompt, so telling the sender they cannot answer it leaks nothing and
//     prevents a dead-end where the prompt hangs until timeout.
//   - a privileged command or button (/cd, /dir, folder buttons) from a chat
//     that may otherwise use the bot (it is allowed to start): a paired chat
//     is not privileged until the operator says so, and without a word the
//     command just looks broken. A chat that cannot even start still gets
//     nothing.
//   - a registered group actor (an operator explicitly added them) who lacks
//     the action: they are known to the operator, so a concrete, non-leaky
//     explanation is better than silence.
//   - an unregistered member of a group whose Remote Control is enabled, but
//     only for a deliberate command or button (not ordinary chatter):
//     notifyUnknownActor (AuthorizationGateWithLimiter only) is called so the
//     member can see their own ID and pass it to the operator. Without it a
//     group is unusable — nobody can learn the ID the operator needs to add
//     them, and a command looks like the bot is simply broken. Ordinary
//     messages stay silent so the bot is not advertised to members the
//     operator did not invite.
//   - an unregistered member who types /bind CODE (or /pair CODE): the code
//     was minted by the operator for this group, and tryBindGroupActor
//     (AuthorizationGateWithLimiter only) redeems it and adds the sender as a
//     GroupActor with the default start+approve permissions. This is the one
//     unregistered-member message that changes access; it is reachable only
//     after the group's capability allowed the request (GateActor), so a group
//     that is not enabled cannot be joined with a code.
//
// notifyDenied is throttled by limiter, keyed by (target, actor, action) and
// never by the message text: a deliberate command/button or a reply to a
// pending prompt is answered until a repetition budget runs out, and an
// ordinary refused message is explained at most once a window.
// notifyUnknownActor is throttled to once per (group, actor) a window: the
// member only needs to read their ID once. limiter also bounds allowed
// triggers; see TriggerRateLimit.
func AuthorizationGate(store AccessStore, authorizer access.Authorizer, legacyChats ChatStoreInterface, requirePairing bool, pendingForChat func(string) (access.CapabilityName, access.ActionName), notifyDenied func(msg imbot.Message, platform imbot.Platform, botUUID string, action access.ActionName, groupActor bool), mayAnswer ...func(imbot.Message, imbot.Platform, string) bool) OnMessage {
	return AuthorizationGateWithLimiter(store, authorizer, legacyChats, requirePairing, pendingForChat, notifyDenied, nil, nil, nil, mayAnswer...)
}

// AuthorizationGateWithLimiter is AuthorizationGate plus the per-sender
// limiter used to throttle denial notices, the bootstrap reply for a command
// from an unregistered group member (notifyUnknownActor; nil keeps that
// silent), and the redemption of a group invite code (tryBindGroupActor; nil
// refuses codes). A nil limiter is the same as AuthorizationGate.
func AuthorizationGateWithLimiter(store AccessStore, authorizer access.Authorizer, legacyChats ChatStoreInterface, requirePairing bool, pendingForChat func(string) (access.CapabilityName, access.ActionName), notifyDenied func(msg imbot.Message, platform imbot.Platform, botUUID string, action access.ActionName, groupActor bool), notifyUnknownActor func(msg imbot.Message, platform imbot.Platform, botUUID string), tryBindGroupActor func(msg imbot.Message, platform imbot.Platform, botUUID, groupID string), limiter *RateLimiter, mayAnswer ...func(imbot.Message, imbot.Platform, string) bool) OnMessage {
	return func(msg imbot.Message, platform imbot.Platform, botUUID string) bool {
		if store == nil || authorizer == nil {
			return false
		}
		ctx := context.Background()
		externalTarget := msg.GetReplyTarget()
		externalActor := strings.TrimSpace(msg.Sender.ID)
		if externalTarget == "" || externalActor == "" {
			logrus.WithFields(logrus.Fields{
				"bot_uuid": botUUID, "platform": string(platform), "message_id": msg.ID,
				"external_target_id": externalTarget, "external_actor_id": externalActor,
			}).Warn("bot access: dropping inbound message without a chat or sender ID")
			return true
		}
		actor, err := store.UpsertActor(ctx, access.Actor{BotUUID: botUUID, Platform: string(platform), ExternalActorID: externalActor, DisplayName: msg.Sender.DisplayName})
		if err != nil {
			logrus.WithError(err).Warn("bot access: resolve actor")
			return true
		}
		var target access.TargetRef
		if msg.IsGroupMessage() {
			group, err := store.DiscoverGroup(ctx, botUUID, string(platform), externalTarget, msg.Recipient.DisplayName)
			if err != nil {
				logrus.WithError(err).Warn("bot access: resolve group")
				return true
			}
			target = access.TargetRef{Kind: access.TargetGroup, ID: group.ID}
		} else if msg.IsDirectMessage() {
			chat, err := store.DiscoverDirectChat(ctx, botUUID, string(platform), externalTarget)
			if err != nil {
				logrus.WithError(err).Warn("bot access: resolve direct chat")
				return true
			}
			target = access.TargetRef{Kind: access.TargetDirectChat, ID: chat.ID}
			if isPairingBootstrap(msg) {
				return false
			}
			if chat.PeerActorID == "" {
				legacyPaired := legacyChats != nil && legacyChats.IsChatPaired(externalTarget, botUUID)
				// Pairing-disabled Bots historically accepted their direct peer
				// immediately. Materialize that trust as explicit policy instead
				// of leaving the new authorizer stuck on discovered-chat deny.
				//
				// Adapters must report a group press as a group (Telegram and
				// Feishu do since they no longer type every callback "direct");
				// otherwise this branch would create a phantom DirectChat for a
				// group id and pair its first presser.
				if legacyPaired || !requirePairing {
					if err := store.PairDirectChat(ctx, chat.ID, externalActor, msg.Sender.DisplayName); err != nil {
						logrus.WithError(err).Warn("bot access: establish direct peer")
						return true
					}
				}
			}
		} else {
			logrus.WithFields(logrus.Fields{
				"bot_uuid": botUUID, "platform": string(platform), "message_id": msg.ID,
				"external_target_id": externalTarget, "chat_type": string(msg.ChatType),
			}).Warn("bot access: dropping inbound message that is neither direct nor group")
			return true
		}
		var pendingCapability access.CapabilityName
		var pendingAction access.ActionName
		if pendingForChat != nil {
			pendingCapability, pendingAction = pendingForChat(externalTarget)
		}
		capability, action := inboundAction(msg, pendingCapability, pendingAction)
		candidateAnswer := pendingAction == "" && action == access.ActionRemoteControlStart && msg.IsTextContent() && !msg.IsCallback() && len(mayAnswer) > 0 && mayAnswer[0] != nil && mayAnswer[0](msg, platform, botUUID)
		if candidateAnswer {
			capability, action = access.CapabilityRemoteControl, access.ActionRemoteControlApprove
		}
		decision := authorizer.Evaluate(ctx, access.AuthorizationRequest{BotUUID: botUUID, Target: target, ActorID: actor.ID, Capability: capability, Action: action})
		fields := logrus.Fields{
			"event":              "bot.authorization.decision",
			"bot_uuid":           botUUID,
			"platform":           string(platform),
			"capability":         capability,
			"action":             action,
			"target_kind":        target.Kind,
			"target_id":          target.ID,
			"external_target_id": externalTarget,
			"actor_id":           actor.ID,
			"external_actor_id":  externalActor,
			"sender_name":        msg.Sender.DisplayName,
			"group":              msg.IsGroupMessage(),
			"allowed":            decision.Allowed,
			"failed_gate":        decision.FailedGate,
			"reason":             decision.Reason,
		}
		if decision.Allowed {
			// Audit trail: a high-risk action in any chat, and any allowed group
			// message (which member triggered work in the shared chat), is
			// recorded at info. A direct chat's ordinary message is debug so a
			// busy chat does not drown the log.
			if action == access.ActionRemoteControlPrivileged || action == access.ActionRemoteControlApprove || msg.IsGroupMessage() {
				logrus.WithFields(fields).Info("bot authorization granted")
			} else {
				logrus.WithFields(fields).Debug("bot authorization decision")
			}
			return false
		}
		// Two notice budgets, both keyed by (target, actor, action) and never
		// by the message text:
		//   - a deliberate request (a command/button, or a reply to the bot's
		//     own pending prompt) is answered, but a repetition budget stops a
		//     flood from turning denials into outbound spam;
		//   - an ordinary refused message is explained at most once a window,
		//     so varying the text cannot evade the throttle.
		groupActor := msg.IsGroupMessage() && decision.Facts.ActorRegistered
		baseKey := botUUID + "\x00" + target.ID + "\x00" + actor.ID + "\x00" + string(action)
		notifyBudget := func() {
			if notifyDenied == nil {
				return
			}
			if limiter != nil && !limiter.Allow("deny\x00"+baseKey) {
				return
			}
			notifyDenied(msg, platform, botUUID, action, groupActor)
		}
		notifyOnce := func() {
			if notifyDenied == nil {
				return
			}
			if limiter != nil && !limiter.NotifyOnce("notice\x00"+baseKey) {
				return
			}
			notifyDenied(msg, platform, botUUID, action, groupActor)
		}
		if msg.IsGroupMessage() && decision.FailedGate == access.GateActor && decision.Reason == access.ReasonActorNotRegistered {
			// /bind CODE redeems an invite the operator minted for this group.
			// It is handled even when the code is wrong, so the member gets the
			// uniform refusal instead of silence; the invite manager counts
			// failures per sender.
			if tryBindGroupActor != nil && isGroupBindCommand(msg) {
				logrus.WithFields(fields).Info("bot authorization: group invite code presented")
				tryBindGroupActor(msg, platform, botUUID, target.ID)
				return true
			}
			// Any other deliberate command/button gets the member's own IDs so
			// they can be added by hand; ordinary chatter is claimed silently.
			if isExplicitRequest(msg) && notifyUnknownActor != nil {
				actorKey := botUUID + "\x00" + target.ID + "\x00" + actor.ID
				if limiter == nil || limiter.NotifyOnce("unknown\x00"+actorKey) {
					notifyUnknownActor(msg, platform, botUUID)
				}
				logrus.WithFields(fields).Info("bot authorization told an unregistered group actor their ID")
				return true
			}
			logrus.WithFields(fields).Debug("bot authorization decision")
			return true
		}
		if pendingAction != "" || candidateAnswer {
			logrus.WithFields(fields).Warn("bot authorization denied a reply to this bot's pending prompt")
			notifyBudget()
		} else {
			// A file posted in a group is ordinary chatter, not a request to the
			// bot; only commands and buttons there earn a reply.
			chatter := msg.IsGroupMessage() && msg.IsMediaContent()
			switch {
			case action == access.ActionRemoteControlPrivileged && notifyDenied != nil && !chatter:
				// A paired direct chat that may start learns the command needs a
				// permission it has not been granted. A group actor learns it only
				// when the operator added them; otherwise the denial stays silent.
				start := authorizer.Evaluate(ctx, access.AuthorizationRequest{BotUUID: botUUID, Target: target, ActorID: actor.ID, Capability: capability, Action: access.ActionRemoteControlStart})
				if start.Allowed || decision.Facts.ActorRegistered {
					logrus.WithFields(fields).Warn("bot authorization denied a privileged action")
					notifyBudget()
				} else {
					logrus.WithFields(fields).Debug("bot authorization decision")
				}
			case msg.IsGroupMessage() && decision.Facts.ActorRegistered && !chatter:
				// A registered group actor lacking start is told which permission
				// to ask the operator for, once per window for ordinary messages.
				logrus.WithFields(fields).Warn("bot authorization denied a registered group actor")
				notifyOnce()
			case msg.IsGroupMessage() && (decision.FailedGate == access.GateTarget || decision.FailedGate == access.GateTargetCapability):
				// Silent to the group, but the owner looking for why a group
				// gets no answer finds the group id it was looked up by.
				logrus.WithFields(fields).Info("bot authorization denied a group: not enabled or blocked under Remote > Who can control this bot (see reason)")
			default:
				logrus.WithFields(fields).Debug("bot authorization decision")
			}
		}
		return true
	}
}

// UnknownGroupActorText is what a member of an enabled group the operator has
// not added hears after a command or button: their own platform ID (the value
// the operator adds under Remote > Who can control this bot), the group's
// platform ID, and how to be added. The same labels as /help, so the IDs read
// the same wherever they appear.
func UnknownGroupActorText(actorID, chatID string) string {
	text := msgcat.Text(msgcat.KeyHelpYourID, actorID)
	if chatID != "" {
		text += "\n" + msgcat.Text(msgcat.KeyHelpChatID, chatID)
	}
	return text + "\n\n" + msgcat.Text(msgcat.KeyAccessGroupUnknownActor)
}

// isGroupBindCommand reports whether a group message is a /bind or /pair
// invocation (bind is an alias of pair). The gate uses it to route an
// unregistered member's code to the invite redeemer instead of the ID
// bootstrap; the code may be missing, in which case the redeemer replies with
// usage.
func isGroupBindCommand(msg imbot.Message) bool {
	if !msg.IsTextContent() {
		return false
	}
	cmd, ok := imbot.ParseSlashCommand(msg.GetText(), true)
	return ok && (cmd.Name == "pair" || cmd.Name == "bind")
}

// groupBindCode reads the code argument from /bind CODE or /pair CODE.
func groupBindCode(text string) (string, bool) {
	cmd, ok := imbot.ParseSlashCommand(text, true)
	if !ok || (cmd.Name != "pair" && cmd.Name != "bind") {
		return "", false
	}
	code := strings.ToUpper(strings.TrimSpace(cmd.Args))
	return code, code != ""
}

// isExplicitRequest reports whether a message is a deliberate request to the
// bot — a slash command or a button press — as opposed to ordinary chat. Used
// to decide whether an unregistered group member may be told their ID: a
// person who typed a command is asking, while a side conversation is not.
func isExplicitRequest(msg imbot.Message) bool {
	if msg.IsCallback() {
		return true
	}
	_, ok := imbot.ParseSlashCommand(msg.GetText(), msg.IsGroupMessage())
	return ok
}

// DeniedActionText is what a chat is told when its action is denied.
func DeniedActionText(action access.ActionName) string {
	return DeniedActionTextFor(action, false)
}

// DeniedActionTextFor chooses the copy for a denied action. groupActor is true
// when the denied sender is an operator-added member of a group, where an
// approve denial is about that account's permission in the group rather than
// about this chat or binding.
func DeniedActionTextFor(action access.ActionName, groupActor bool) string {
	switch action {
	case access.ActionRemoteControlPrivileged:
		return msgcat.Text(msgcat.KeyAccessDeniedPrivileged)
	case access.ActionRemoteControlApprove:
		if groupActor {
			return msgcat.Text(msgcat.KeyAccessDeniedApproveGroupActor)
		}
		return msgcat.Text(msgcat.KeyAccessDeniedApprove)
	default:
		return msgcat.Text(msgcat.KeyAccessDeniedStart)
	}
}
