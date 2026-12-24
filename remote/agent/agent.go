// Package agent is the port between Remote and whatever answers a chat: Remote
// brings IM messages, commands and button presses in; the agent says where the
// chat is and what to do with them. Projects implements it; a test fakes it.
//
// Types are plain data keyed by platform and chat id, with no imbot types, so
// an implementation lives in another module.
package agent

import (
	"slices"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// ChatRef identifies the IM chat an inbound call comes from, and the bot it
// came through.
type ChatRef struct {
	Platform string
	ChatID   string
	// BotUUID is the bot the chat wrote through; replies go back through it.
	BotUUID string
	// Profile is the launch profile a chat's first session runs under (the
	// bot's default agent); empty for the default.
	Profile string
	// AuthorizeAnswer checks the current sender's approval permission at the
	// point a text reply is consumed. Nil means the host has no access policy.
	AuthorizeAnswer func() bool
	// AuthorizeStart prevents a message admitted as a possible answer from
	// starting or continuing a session if its request has settled meanwhile.
	AuthorizeStart func() bool
	// AuthorizePrivileged reports whether the current sender may use privileged
	// actions (the same check a privileged command passes). Nil means the role
	// cannot be determined; a schedule write from a group then fails closed.
	AuthorizePrivileged func() bool
	// Group says the message came from a group chat, and ActorID / ActorName
	// identify the sender for audit.
	Group     bool
	ActorID   string
	ActorName string
}

// ChatPlace says where a chat is. The zero value is a chat with no place yet.
type ChatPlace struct {
	// Bound is true when the chat has a session, or a folder its next message
	// starts one in.
	Bound bool
	// Folder is the folder the chat is on or has picked for its next session;
	// empty when it is on a project.
	Folder string
	// ProjectID is the project whose coordinator the chat talks to; empty
	// when it is on a folder.
	ProjectID string
}

// UnbindInfo says what a chat was bound to when Unbind removed it. The zero
// value is a chat that had no binding.
type UnbindInfo struct {
	// Bound is false when the chat had no binding, so nothing was removed.
	Bound bool
	// Folder, ProjectID and ThreadID describe the removed binding for an audit
	// line; empty when not applicable.
	Folder    string
	ProjectID string
	ThreadID  string
}

// MaxFiles is the most files one message carries, from a chat or the web
// (Projects' MaxAttachments is this value).
const MaxFiles = 20

// File is a file a chat sent, saved on local disk at Path under its own Name.
type File struct {
	Name string
	Path string
}

// ProjectChoice is a project a chat can switch to.
type ProjectChoice struct {
	ID   string
	Name string
	// Starred is the project's star, set in the Web and stored by Projects:
	// the project list marks it with a star but keeps its own order.
	Starred bool
}

// Chat is how Remote hands a chat to an agent.
type Chat interface {
	// Post hands a message to the chat's session. handled is false when the
	// chat has no place with the agent.
	Post(ref ChatRef, text string, files []File) (handled bool, err error)
	// Command runs a session command (see Commands). handled is false when
	// the chat has no place or the command is not one of those.
	Command(ref ChatRef, name, arg string) (handled bool, reply string, err error)
	// Answer answers a session's approval or question with the value a chat
	// chose. reply, when set, is what to tell the chat.
	Answer(ref ChatRef, threadID, requestID, value string) (reply string, err error)
	// Place says where the chat is.
	Place(ref ChatRef) (ChatPlace, error)
	// ToFolder moves the chat to a folder (an absolute path that exists): its
	// next message starts a new session there. With ifNew a chat that already
	// has a place is left alone.
	ToFolder(ref ChatRef, folder string, ifNew bool) error
	// ToProject moves the chat to a project's coordinator.
	ToProject(ref ChatRef, projectID string) error
	// Unbind removes the chat's binding: its messages stop routing to the
	// thread, folder or project, and that thread's replies stop coming here.
	// It is idempotent — a chat with no binding reports Bound=false and is not
	// an error.
	Unbind(ref ChatRef) (UnbindInfo, error)
	// Folders lists the existing working folders.
	Folders() ([]string, error)
	// Projects lists the projects, excluding working folders.
	Projects() ([]ProjectChoice, error)
}

// TextAnswerCandidate optionally identifies a chat message that may answer a
// pending request. The final answer and ordinary-message paths still authorize.
type TextAnswerCandidate interface {
	MayAnswerText(ref ChatRef, text string) bool
}

// CommandSpec describes a chat command the agent runs: the platform command
// menu and /help are built from these, so a command is described once.
type CommandSpec struct {
	// Name is the command word, without the slash.
	Name string
	// Usage is how it is typed, e.g. "/verbose on|off".
	Usage string
	// Help is the one-sentence description, capitalised, no final period.
	Help string
	// Order places it among all commands; higher is listed first.
	Order int
	// Web: the web composer offers it as a built-in too (Projects), so a
	// skill or custom command may not take its name. One table for both.
	Web bool
	// Control is the kind of control the command runs on the session, ""
	// when it runs none (it reads or moves the chat, or starts a session). A
	// host can hide a command whose control its agent lacks.
	Control agentboot.ControlKind
}

// The session commands an agent runs for a chat.
const (
	CommandSession = "session"
	CommandNew     = "new"
	CommandStop    = "stop"
	CommandClear   = "clear"
	CommandStatus  = "status"
	CommandVerbose = "verbose"
	CommandYolo    = "yolo"
	// CommandCompact compacts the session's conversation; the result comes
	// back as the session's next reply.
	CommandCompact = "compact"
	// CommandBtw asks a quick question beside the session, without adding it
	// to the conversation; the answer comes back as a chat message.
	CommandBtw = "btw"
)

var commands = []CommandSpec{
	{CommandSession, msgcat.Text(msgcat.KeyCmdSessionUsage), msgcat.Text(msgcat.KeyCmdSessionHelp), 80, false, ""},
	{CommandNew, msgcat.Text(msgcat.KeyCmdNewUsage), msgcat.Text(msgcat.KeyCmdNewHelp), 79, false, ""},
	{CommandStop, msgcat.Text(msgcat.KeyCmdStopUsage), msgcat.Text(msgcat.KeyCmdStopHelp), 78, false, agentboot.ControlInterrupt},
	{CommandClear, msgcat.Text(msgcat.KeyCmdClearUsage), msgcat.Text(msgcat.KeyCmdClearHelp), 77, true, ""},
	{CommandStatus, msgcat.Text(msgcat.KeyCmdStatusUsage), msgcat.Text(msgcat.KeyCmdStatusHelp), 76, false, ""},
	{CommandVerbose, msgcat.Text(msgcat.KeyCmdVerboseUsage), msgcat.Text(msgcat.KeyCmdVerboseHelp), 75, false, ""},
	{CommandYolo, msgcat.Text(msgcat.KeyCmdYoloUsage), msgcat.Text(msgcat.KeyCmdYoloHelp), 74, false, agentboot.ControlSetPermissionMode},
	{CommandCompact, msgcat.Text(msgcat.KeyCmdCompactUsage), msgcat.Text(msgcat.KeyCmdCompactHelp), 73, true, agentboot.ControlCompact},
	{CommandBtw, msgcat.Text(msgcat.KeyCmdBtwUsage), msgcat.Text(msgcat.KeyCmdBtwHelp), 72, true, agentboot.ControlSideQuestion},
}

// Commands are the session commands, in listing order.
func Commands() []CommandSpec { return slices.Clone(commands) }

// WebCommandNames are the commands the web composer offers as built-ins, in
// listing order.
func WebCommandNames() []string {
	var names []string
	for _, c := range commands {
		if c.Web {
			names = append(names, c.Name)
		}
	}
	return names
}

// IsCommand reports whether name is one of Commands.
func IsCommand(name string) bool {
	for _, c := range commands {
		if c.Name == name {
			return true
		}
	}
	return false
}
