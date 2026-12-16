package chat

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/agent"
	bot2 "github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/commands"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// ProjectRouter is how a chat talks to Claude Code: through Projects, where
// every chat has a folder or a session (.design/remote-into-projects.md). It
// is the agent port (agent.Chat) plus the host's switch; the host
// implements it (see internal/server/module/projects). A BotHandler without
// one, or with Projects switched off, gives chats access and notifications
// only.
type ProjectRouter interface {
	agent.Chat
	// Enabled reports whether chats are handled by Projects at all (its
	// switch). When it is off a chat gets no Claude Code, only pairing and
	// notifications.
	Enabled() bool
}

// ProjectAnswerPayload names the callbacks of a Projects prompt's buttons.
const ProjectAnswerPayload = agent.AnswerPayload

// SetProjectRouter plugs in the router; nil turns chat control off.
func (h *BotHandler) SetProjectRouter(r ProjectRouter) { h.projectRouter = r }

// chatControlOff is what a chat hears while Projects is switched off.

// noPlace is what a chat hears when it has no place in Projects, because
// neither its folder nor the bot's default could be used.

// projectsOn reports whether chats are handled by Projects.
func (h *BotHandler) projectsOn() bool {
	return h.projectRouter != nil && h.projectRouter.Enabled()
}

// adoptChat gives a chat that has no place in Projects yet one: its folder
// (/cd) or the bot's default folder.
//
// A group's place is shared by every member, and the design treats changing
// it as a privileged action (/cd, the folder buttons). Handing an unbound
// group the bot's default folder merely because one authorized member sent an
// ordinary message would let that member choose the group's working folder
// implicitly — the bot default can be the process directory or home. So an
// unbound group is adopted only for a sender with privileged access; others
// hear that the group has no folder yet and the operator picks one.
func (h *BotHandler) adoptChat(hCtx HandlerContext) {
	if hCtx.Group && !h.privilegedAllowed(hCtx) {
		return
	}
	ref := h.folderRef(hCtx)
	if folder, ok := h.getProjectPath(hCtx); ok {
		err := h.projectRouter.ToFolder(ref, folder, true)
		if err == nil {
			return
		}
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("The chat's folder cannot be used; trying the default")
	}
	if err := h.projectRouter.ToFolder(ref, h.defaultProjectPath(), true); err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to give the chat a folder in Projects")
	}
}

// moveChatToFolder moves a chat that changed folder (/cd, /dir) there in
// Projects, so its next message starts a session in it. It reports whether
// it did, having said why not.
func (h *BotHandler) moveChatToFolder(hCtx HandlerContext, folder string) bool {
	if !h.projectsOn() {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectsOff))
		return false
	}
	if err := h.projectRouter.ToFolder(h.folderRef(hCtx), folder, false); err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersMoveFailed, folder, err))
		return false
	}
	return true
}

func (h *BotHandler) chatRef(hCtx HandlerContext) agent.ChatRef {
	return agent.ChatRef{
		Platform:  string(hCtx.Platform),
		BotUUID:   hCtx.BotUUID,
		ChatID:    hCtx.ChatID,
		Group:     hCtx.Group || hCtx.Message.IsGroupMessage(),
		ActorID:   hCtx.SenderID,
		ActorName: hCtx.Message.Sender.DisplayName,
	}
}

// folderRef is the chat moving to a folder, with the bot's profile.
func (h *BotHandler) folderRef(hCtx HandlerContext) agent.ChatRef {
	ref := h.chatRef(hCtx)
	ref.Profile = botProfile(h.currentSetting().DefaultAgent)
	return ref
}

// botProfile is the Claude Code profile a bot's default agent names:
// "claude_code:<id>" is profile <id>; "" and "claude_code" are the default.
func botProfile(defaultAgent string) string {
	id, _ := strings.CutPrefix(strings.TrimSpace(defaultAgent), "claude_code:")
	if id == "claude_code" {
		return ""
	}
	return id
}

// stripAgentPrefix drops the old agent words ("@cc fix it", "/tb hi"): every
// chat talks to Claude Code in its folder.
func stripAgentPrefix(text string) string {
	t := strings.TrimSpace(text)
	for _, p := range []string{"@cc", "/cc", "@tb", "/tb"} {
		if t == p {
			return ""
		}
		if rest, ok := strings.CutPrefix(t, p+" "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return text
}

// routeToProject sends a chat's text to its session.
func (h *BotHandler) routeToProject(hCtx HandlerContext, text string) {
	if text = stripAgentPrefix(text); text == "" {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatJustSendMessage))
		return
	}
	h.deliverToProject(hCtx, text, nil)
}

// deliverToProject hands a message to the chat's session and says why when
// it could not be delivered.
func (h *BotHandler) deliverToProject(hCtx HandlerContext, text string, files []agent.File) {
	ref := h.chatRef(hCtx)
	if h.answerAllowed != nil {
		ref.AuthorizeAnswer = func() bool {
			return h.answerAllowed(hCtx.Platform, hCtx.BotUUID, hCtx.ChatID, hCtx.SenderID, hCtx.Message.IsGroupMessage())
		}
	}
	if h.startAllowed != nil {
		ref.AuthorizeStart = func() bool {
			return h.startAllowed(hCtx.Platform, hCtx.BotUUID, hCtx.ChatID, hCtx.SenderID, hCtx.Message.IsGroupMessage())
		}
	}
	// Without a privilege checker the role is unknown; Projects fails schedule
	// writes from a group closed rather than treating silence as permission.
	if h.privileged != nil {
		ref.AuthorizePrivileged = func() bool { return h.privilegedAllowed(hCtx) }
	}
	handled, err := h.projectRouter.Post(ref, text, files)
	switch {
	case !handled:
		if hCtx.Group {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatGroupNoFolder))
		} else {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatNoFolder))
		}
	case err != nil:
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to deliver chat message to its project")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatDeliverFailed, err))
	}
}

// routeMediaToProject sends a chat's files, with their caption, to its
// session: each is downloaded (FileStore's types and sizes), handed over,
// then removed. Projects copies each into the thread's uploads, as it does a
// file attached on the web, so the session reads it at a local path. A bot
// whose platform needs its API to fetch a file (a key, a token, a decrypt
// key) downloads it itself (core.MediaDownloader). Nothing is sent when one
// cannot be taken, and the chat is told why.
func (h *BotHandler) routeMediaToProject(hCtx HandlerContext, mc *imbot.MediaContent) {
	if mc == nil || len(mc.Media) == 0 {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatNoFile))
		return
	}
	if token := h.botSetting.Auth["token"]; token != "" && strings.HasPrefix(mc.Media[0].URL, "tgfile://") {
		h.fileStore.SetTelegramToken(token)
	}
	var dl imbot.MediaDownloader
	if hCtx.Bot != nil {
		dl, _ = hCtx.Bot.(imbot.MediaDownloader)
	}
	dir, err := os.MkdirTemp("", "tb-chat-files-")
	if err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatSaveFilesFailed, err))
		return
	}
	defer os.RemoveAll(dir)
	files := make([]agent.File, 0, len(mc.Media))
	for _, m := range mc.Media {
		stored, err := h.fileStore.SaveAttachment(h.ctx, dir, m, dl)
		var unsupported *UnsupportedTypeError
		switch {
		case errors.As(err, &unsupported):
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatFileTypeUnsupported, unsupported.Kind))
			return
		case err != nil:
			logrus.WithError(err).WithFields(logrus.Fields{"chat_id": hCtx.ChatID, "platform": string(hCtx.Platform), "type": m.Type}).
				Warn("Failed to download a file a chat sent")
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatDownloadFailed, err))
			return
		}
		files = append(files, agent.File{Name: stored.Filename, Path: stored.Path})
	}
	h.reactReceived(hCtx)
	h.deliverToProject(hCtx, strings.TrimSpace(mc.Caption), files)
}

// projectDirectory lists projects or switches to the coordinator shown in the
// last list. Snapshotting the IDs prevents concurrent list reorder from
// selecting a different project than the user saw.
func (h *BotHandler) projectDirectory(hCtx HandlerContext, arg string) {
	if !h.projectsOn() {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectSelectionUnavailable))
		return
	}
	ref := h.chatRef(hCtx)
	arg = strings.TrimSpace(arg)
	if arg == "" {
		choices, err := h.projectRouter.Projects()
		if err != nil {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatListProjectsFailed, err))
			return
		}
		place, err := h.projectRouter.Place(ref)
		if err != nil {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatListProjectsFailed, err))
			return
		}
		current := place.ProjectID
		h.projectListsMu.Lock()
		if h.projectLists == nil {
			h.projectLists = map[string][]agent.ProjectChoice{}
		}
		h.projectLists[hCtx.ChatID] = append([]agent.ProjectChoice(nil), choices...)
		h.projectListsMu.Unlock()
		if len(choices) == 0 {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatNoProjects))
			return
		}
		if hCtx.Platform == imbot.PlatformFeishu && !hCtx.Group && h.sendProjectCard(hCtx, place, choices) {
			return
		}
		out := projectListText(choices, current) + msgcat.Text(msgcat.KeyChatProjectListHint)
		h.SendText(hCtx, out)
		return
	}
	var list []agent.ProjectChoice
	if n, valid := bot2.ParseListNumber(arg); valid {
		h.projectListsMu.Lock()
		list = append(list, h.projectLists[hCtx.ChatID]...)
		h.projectListsMu.Unlock()
		if n < 1 || n > len(list) {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectUsage))
			return
		}
		h.switchProject(hCtx, ref, list[n-1])
		return
	}
	choices, err := h.projectRouter.Projects()
	if err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatListProjectsFailed, err))
		return
	}
	got := matchProjects(choices, arg)
	switch len(got) {
	case 0:
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectNoMatch, arg, projectListText(choices, "")))
	case 1:
		h.switchProject(hCtx, ref, got[0])
	default:
		h.projectListsMu.Lock()
		if h.projectLists == nil {
			h.projectLists = map[string][]agent.ProjectChoice{}
		}
		h.projectLists[hCtx.ChatID] = append([]agent.ProjectChoice(nil), got...)
		h.projectListsMu.Unlock()
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectAmbiguous, arg, projectListText(got, "")))
	}
}

func (h *BotHandler) switchProject(hCtx HandlerContext, ref agent.ChatRef, chosen agent.ProjectChoice) {
	h.SendText(hCtx, h.switchProjectReply(ref, chosen))
}

func (h *BotHandler) switchProjectReply(ref agent.ChatRef, chosen agent.ProjectChoice) string {
	if err := h.projectRouter.ToProject(ref, chosen.ID); err != nil {
		return msgcat.Text(msgcat.KeyChatSwitchProjectFailed, err)
	}
	return msgcat.Text(msgcat.KeyChatSwitchedProject, chosen.Name)
}

// isMuteCommand reports whether the parsed command is /mute. /mute must not
// adopt the chat into a folder first, or an unbound chat would grow a folder
// only to have its binding removed.
func isMuteCommand(cmd imbot.SlashCommand, ok bool) bool {
	return ok && commands.Canonical(cmd.Name) == "mute"
}

// privilegedAllowed reports whether the sender may use privileged actions; a
// host without an access policy lets everyone.
func (h *BotHandler) privilegedAllowed(hCtx HandlerContext) bool {
	if h.privileged == nil {
		return true
	}
	return h.privileged(hCtx.Platform, hCtx.BotUUID, hCtx.ChatID, hCtx.SenderID, hCtx.Group)
}

// muteChat runs /mute: it removes this chat's binding, the same delete the
// Web's unbind performs. The chat then has no place in Projects until it is
// bound again (/cd or the Web). It is idempotent — an unbound chat hears so,
// not an error.
//
// There is no Projects-off guard: the command registry is only reached after
// HandleMessage checked projectsOn, and if the switch flips meanwhile Unbind
// reports "Projects is switched off" through the error path below.
func (h *BotHandler) muteChat(hCtx HandlerContext) {
	// In a group an unbind changes the chat for every member, so it needs
	// privileged access. The AuthorizationGate already denies it before here;
	// this is the host-less path's gate.
	if hCtx.Group && !h.privilegedAllowed(hCtx) {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatGroupUnbindNeedsPrivileged))
		return
	}
	res, err := h.projectRouter.Unbind(h.chatRef(hCtx))
	if err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to unbind a chat")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatUnbindFailed, err))
		return
	}
	logrus.WithFields(logrus.Fields{
		"action":     "imbot.channel.unbind",
		"by":         "chat",
		"sender_id":  hCtx.SenderID,
		"bot_uuid":   hCtx.BotUUID,
		"platform":   string(hCtx.Platform),
		"chat_id":    hCtx.ChatID,
		"was_bound":  res.Bound,
		"thread_id":  res.ThreadID,
		"project_id": res.ProjectID,
		"folder":     res.Folder,
	}).Info("IM chat unbound by /mute")
	if !res.Bound {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatNotBound))
		return
	}
	h.SendText(hCtx, msgcat.Text(msgcat.KeyChatUnbound))
}

// projectListText numbers the projects, marking the ones the user starred and
// the one the chat is on. A star never moves a project: the numbers follow the
// list's own (creation) order, so /project N keeps meaning what the last list
// said.
func projectListText(choices []agent.ProjectChoice, current string) string {
	var out strings.Builder
	out.WriteString(msgcat.Text(msgcat.KeyChatProjectListHeader))
	for i, p := range choices {
		marker := ""
		if p.Starred {
			marker = " ⭐"
		}
		if p.ID == current {
			marker += " ✓"
		}
		fmt.Fprintf(&out, msgcat.Text(msgcat.KeyChatProjectListEntry), i+1, p.Name, marker)
	}
	return strings.TrimRight(out.String(), "\n")
}

// matchProjects narrows projects by name, ignoring case, to the best kind of
// match found: exact, else prefix, else part of the name.
func matchProjects(choices []agent.ProjectChoice, q string) []agent.ProjectChoice {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	for _, match := range []func(name string) bool{
		func(n string) bool { return n == q },
		func(n string) bool { return strings.HasPrefix(n, q) },
		func(n string) bool { return strings.Contains(n, q) },
	} {
		var got []agent.ProjectChoice
		for _, p := range choices {
			if match(strings.ToLower(p.Name)) {
				got = append(got, p)
			}
		}
		if len(got) > 0 {
			return got
		}
	}
	return nil
}

// projectCommand reads a chat command that Projects runs (see
// agent.Commands); the text after it is the argument. ok is false
// for anything else.
func projectCommand(text string, group bool) (name, arg string, ok bool) {
	cmd, ok := imbot.ParseSlashCommand(text, group)
	if !ok {
		return "", "", false
	}
	name = commands.Canonical(cmd.Name)
	if !isSessionCommand(name) {
		return "", "", false
	}
	return name, cmd.Args, true
}

// runProjectCommand runs a session command in Projects and tells the chat
// the result.
func (h *BotHandler) runProjectCommand(hCtx HandlerContext, name, arg string) {
	if !h.projectsOn() {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatProjectsOff))
		return
	}
	handled, reply, err := h.projectRouter.Command(h.chatRef(hCtx), name, arg)
	switch {
	case !handled:
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatNoFolder))
	case err != nil:
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to run a chat command in its project")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatCommandFailed, err))
	case reply != "":
		h.SendText(hCtx, reply)
	}
}

// routeProjectAnswer hands a press on a Projects prompt to the project.
func (h *BotHandler) routeProjectAnswer(hCtx HandlerContext, threadID, requestID, choice string) {
	if h.projectRouter == nil || threadID == "" || requestID == "" || choice == "" {
		return
	}
	// The AuthorizationGate already classifies a Projects answer button ("pj")
	// as remote_control.approve, but the project router's Answer has no second
	// check of its own. Re-check here so a future payload shape cannot answer a
	// thread by bypassing the gate, and so a group member without approve
	// cannot decide for everyone even on the host-less path.
	if h.answerAllowed != nil && !h.answerAllowed(hCtx.Platform, hCtx.BotUUID, hCtx.ChatID, hCtx.SenderID, hCtx.Group) {
		h.SendText(hCtx, bot2.DeniedActionTextFor(access.ActionRemoteControlApprove, hCtx.Group))
		return
	}
	reply, err := h.projectRouter.Answer(h.chatRef(hCtx), threadID, requestID, choice)
	if err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to answer a project's request")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatAnswerFailed, err))
		return
	}
	if reply != "" {
		h.SendText(hCtx, reply)
	}
}
