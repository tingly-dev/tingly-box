package chat

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/agent"
	bot2 "github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/commands"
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
const chatControlOff = "Chatting with Claude Code from here is off. Turn on Projects in Tingly Box to use it."

// noPlace is what a chat hears when it has no place in Projects, because
// neither its folder nor the bot's default could be used.
const noPlace = "This chat has no folder to work in yet. /cd <path> picks one."

// projectsOn reports whether chats are handled by Projects.
func (h *BotHandler) projectsOn() bool {
	return h.projectRouter != nil && h.projectRouter.Enabled()
}

// adoptChat gives a chat that has no place in Projects yet one: its folder
// (/cd) or the bot's default folder.
func (h *BotHandler) adoptChat(hCtx HandlerContext) {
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
		h.SendText(hCtx, chatControlOff)
		return false
	}
	if err := h.projectRouter.ToFolder(h.folderRef(hCtx), folder, false); err != nil {
		h.SendText(hCtx, fmt.Sprintf("Could not move this chat to %s: %v", folder, err))
		return false
	}
	return true
}

func (h *BotHandler) chatRef(hCtx HandlerContext) agent.ChatRef {
	return agent.ChatRef{
		Platform: string(hCtx.Platform),
		BotUUID:  hCtx.BotUUID,
		ChatID:   hCtx.ChatID,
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
		h.SendText(hCtx, "This chat talks to Claude Code; just send your message.")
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
	handled, err := h.projectRouter.Post(ref, text, files)
	switch {
	case !handled:
		h.SendText(hCtx, noPlace)
	case err != nil:
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to deliver chat message to its project")
		h.SendText(hCtx, "Could not send this to the project: "+err.Error())
	}
}

// routeMediaToProject sends a chat's files, with their caption, to its
// session: each is downloaded (FileStore's types and sizes), handed over,
// then removed. Nothing is sent when one cannot be taken.
func (h *BotHandler) routeMediaToProject(hCtx HandlerContext, mc *imbot.MediaContent) {
	if mc == nil || len(mc.Media) == 0 {
		h.SendText(hCtx, "This message has no file in it.")
		return
	}
	if strings.HasPrefix(mc.Media[0].URL, "tgfile://") {
		if token := h.botSetting.Auth["token"]; token != "" {
			h.fileStore.SetTelegramToken(token)
		}
	}
	dir, err := os.MkdirTemp("", "tb-chat-files-")
	if err != nil {
		h.SendText(hCtx, "Could not save the files: "+err.Error())
		return
	}
	defer os.RemoveAll(dir)
	files := make([]agent.File, 0, len(mc.Media))
	for _, m := range mc.Media {
		if !h.fileStore.IsAllowedType(m.MimeType) {
			kind := m.MimeType
			if kind == "" {
				kind = m.Filename
			}
			h.SendText(hCtx, fmt.Sprintf("File type not supported: %s", kind))
			return
		}
		stored, err := h.fileStore.DownloadFile(h.ctx, dir, m.URL, m.MimeType, m.Filename)
		if err != nil {
			h.SendText(hCtx, fmt.Sprintf("Failed to download file: %v", err))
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
		h.SendText(hCtx, "Project selection is not available.")
		return
	}
	ref := h.chatRef(hCtx)
	arg = strings.TrimSpace(arg)
	if arg == "" {
		choices, err := h.projectRouter.Projects()
		if err != nil {
			h.SendText(hCtx, "Could not list projects: "+err.Error())
			return
		}
		place, err := h.projectRouter.Place(ref)
		if err != nil {
			h.SendText(hCtx, "Could not list projects: "+err.Error())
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
			h.SendText(hCtx, "No projects are available.")
			return
		}
		out := projectListText(choices, current) + "\n\n/project <number or name> switches to its coordinator."
		h.SendText(hCtx, out)
		return
	}
	var list []agent.ProjectChoice
	if n, valid := bot2.ParseListNumber(arg); valid {
		h.projectListsMu.Lock()
		list = append(list, h.projectLists[hCtx.ChatID]...)
		h.projectListsMu.Unlock()
		if n < 1 || n > len(list) {
			h.SendText(hCtx, "Use /project to list projects, then /project <number or name> to switch.")
			return
		}
		h.switchProject(hCtx, ref, list[n-1])
		return
	}
	choices, err := h.projectRouter.Projects()
	if err != nil {
		h.SendText(hCtx, "Could not list projects: "+err.Error())
		return
	}
	got := matchProjects(choices, arg)
	switch len(got) {
	case 0:
		h.SendText(hCtx, fmt.Sprintf("No project matches %q.\n\n%s", arg, projectListText(choices, "")))
	case 1:
		h.switchProject(hCtx, ref, got[0])
	default:
		h.projectListsMu.Lock()
		if h.projectLists == nil {
			h.projectLists = map[string][]agent.ProjectChoice{}
		}
		h.projectLists[hCtx.ChatID] = append([]agent.ProjectChoice(nil), got...)
		h.projectListsMu.Unlock()
		h.SendText(hCtx, fmt.Sprintf("More than one project matches %q:\n%s\n/project <number> picks one.", arg, projectListText(got, "")))
	}
}

func (h *BotHandler) switchProject(hCtx HandlerContext, ref agent.ChatRef, chosen agent.ProjectChoice) {
	if err := h.projectRouter.ToProject(ref, chosen.ID); err != nil {
		h.SendText(hCtx, "Could not switch project: "+err.Error())
		return
	}
	// Moving to a project is a binding: it lifts a previous /mute.
	h.clearMute(hCtx.ChatID)
	h.SendText(hCtx, "This chat now talks to the coordinator of "+chosen.Name+".")
}

// isMuteCommand reports whether text is /mute (case-insensitive, an alias or
// not, with any decoration a group needs). /mute must not adopt the chat into
// a folder first, or an unbound chat would look bound and grow a folder only
// to have it removed.
func isMuteCommand(text string, group bool) bool {
	cmd, ok := imbot.ParseSlashCommand(text, group)
	if !ok {
		return false
	}
	return commands.Canonical(cmd.Name) == "mute"
}

// isChatMuted reports whether /mute left the chat quiet. A chat that was never
// stored is not muted.
func (h *BotHandler) isChatMuted(chatID string) bool {
	c, err := h.chatStore.GetChat(chatID)
	return err == nil && c != nil && c.Muted
}

// setChatMuted remembers (or clears) the chat's muted flag. Setting it creates
// the chat row if missing; clearing leaves a missing row alone.
func (h *BotHandler) setChatMuted(chatID string, muted bool) error {
	if muted {
		c, err := h.chatStore.GetChat(chatID)
		if err != nil {
			return err
		}
		if c == nil {
			if _, err := h.chatStore.GetOrCreateChat(chatID, h.botSetting.Platform); err != nil {
				return err
			}
		}
	}
	return h.chatStore.UpdateChat(chatID, func(c *bot2.Chat) {
		c.Muted = muted
		if muted {
			c.MutedAt = time.Now().UTC()
		} else {
			c.MutedAt = time.Time{}
		}
	})
}

// clearMute lifts a previous /mute after the chat is bound again in the chat
// (/cd, /project).
func (h *BotHandler) clearMute(chatID string) {
	if err := h.setChatMuted(chatID, false); err != nil {
		logrus.WithError(err).WithField("chatID", chatID).Warn("Failed to clear the chat's mute")
	}
}

// privilegedAllowed reports whether the sender may use privileged actions; a
// host without an access policy lets everyone.
func (h *BotHandler) privilegedAllowed(hCtx HandlerContext) bool {
	if h.privileged == nil {
		return true
	}
	return h.privileged(hCtx.Platform, hCtx.BotUUID, hCtx.ChatID, hCtx.SenderID, hCtx.Group)
}

// muteChat runs /mute: it unbinds the chat in Projects (the same delete the
// Web's unbind performs) and remembers the chat is muted, so its next message
// is not adopted back into a folder and its ordinary messages are ignored.
// Commands still answer, so /cd (or a binding made on the Web) resumes it.
func (h *BotHandler) muteChat(hCtx HandlerContext) {
	if !h.projectsOn() {
		h.SendText(hCtx, chatControlOff)
		return
	}
	// In a group an unbind changes the chat for every member, so it needs
	// privileged access. The AuthorizationGate already denies it before here;
	// this is the host-less path's gate.
	if hCtx.Group && !h.privilegedAllowed(hCtx) {
		h.SendText(hCtx, "Only an operator with privileged access can unbind this group.")
		return
	}
	res, err := h.projectRouter.Unbind(h.chatRef(hCtx))
	if err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to unbind a chat")
		h.SendText(hCtx, "Could not unbind this chat: "+err.Error())
		return
	}
	if err := h.setChatMuted(hCtx.ChatID, true); err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to remember the chat is muted")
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
		h.SendText(hCtx, "This chat is already unbound and stays quiet. Send /cd <folder> or rebind it in the Web app to resume.")
		return
	}
	h.SendText(hCtx, "🔇 Unbound. This chat no longer receives replies. Send /cd <folder> or rebind it in the Web app to resume.")
}

// projectListText numbers the projects, marking the one the chat is on.
func projectListText(choices []agent.ProjectChoice, current string) string {
	var out strings.Builder
	out.WriteString("Projects:\n")
	for i, p := range choices {
		marker := ""
		if p.ID == current {
			marker = " ✓"
		}
		fmt.Fprintf(&out, "  %d. %s%s\n", i+1, p.Name, marker)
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
		h.SendText(hCtx, chatControlOff)
		return
	}
	handled, reply, err := h.projectRouter.Command(h.chatRef(hCtx), name, arg)
	switch {
	case !handled:
		h.SendText(hCtx, noPlace)
	case err != nil:
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to run a chat command in its project")
		h.SendText(hCtx, "Could not do that: "+err.Error())
	case reply != "":
		h.SendText(hCtx, reply)
	}
}

// routeProjectAnswer hands a press on a Projects prompt to the project.
func (h *BotHandler) routeProjectAnswer(hCtx HandlerContext, threadID, requestID, choice string) {
	if h.projectRouter == nil || threadID == "" || requestID == "" || choice == "" {
		return
	}
	reply, err := h.projectRouter.Answer(h.chatRef(hCtx), threadID, requestID, choice)
	if err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to answer a project's request")
		h.SendText(hCtx, "Could not answer: "+err.Error())
		return
	}
	if reply != "" {
		h.SendText(hCtx, reply)
	}
}
