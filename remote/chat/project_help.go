package chat

import (
	"strings"

	"github.com/tingly-dev/tingly-box/remote/commands"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// helpText is /help: the commands this chat can run
// (.design/remote-into-projects.md, "命令精简"), and the ids the notify API
// asks for. privileged is whether the chat has the "Any folder and files"
// permission: without it /cd is not offered and /dir only picks from the
// registered folders; in a group, where every folder and project command
// needs it, none of the three is. The lines come from commandSpecs, the same
// list the platform menu is built from.
func helpText(senderID, chatID string, privileged, group bool) string {
	lines := []string{msgcat.Text(msgcat.KeyHelpHeader), msgcat.Text(msgcat.KeyHelpShortcut)}
	for _, c := range commandSpecs() {
		if usage, ok := c.usageFor(privileged, group); ok {
			if aliases := commands.Aliases(c.Name); len(aliases) > 0 {
				usage += " (/" + strings.Join(aliases, ", /") + ")"
			}
			lines = append(lines, usage+": "+c.Help)
		}
	}
	lines = append(lines,
		msgcat.Text(msgcat.KeyHelpThreadSyntax),
		"",
		msgcat.Text(msgcat.KeyHelpYourID, senderID),
	)
	if chatID != "" {
		lines = append(lines, msgcat.Text(msgcat.KeyHelpChatID, chatID))
	}
	return strings.Join(lines, "\n")
}
