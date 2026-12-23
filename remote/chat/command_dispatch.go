package chat

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// cmdJoinPrimary is the join command name (used in HandleMessage for group whitelist message)
const cmdJoinPrimary = "/join"

// handleSlashCommand runs a slash command from the registry; it reports
// false for one the registry does not have.
func (h *BotHandler) handleSlashCommand(hCtx HandlerContext, text string) bool {
	cmd, ok := imbot.ParseSlashCommand(text, hCtx.Message.IsGroupMessage())
	if !ok || h.commandRegistry == nil {
		return false
	}
	name := cmd.Name
	if name == "" {
		name = "help"
	}
	handler, ok := h.commandRegistry.Match(name)
	if !ok {
		return false
	}
	cmdCtx := imbot.NewHandlerContext(hCtx.Bot, hCtx.ChatID, hCtx.SenderID, hCtx.Platform).
		WithText(cmd.Text()).
		WithDirectMessage(hCtx.IsDirect()).
		WithMessageID(hCtx.MessageID)
	if err := handler(cmdCtx, strings.Fields(cmd.Args)); err != nil {
		logrus.WithError(err).WithField("command", name).Error("Command handler failed")
	}
	return true
}

// buildDirText builds the plain-text body for /dir replies. The same
// string is used by every platform so the information shown is always identical.
func buildDirText(currentPath string, paths []string) string {
	var buf strings.Builder
	if currentPath != "" {
		buf.WriteString(msgcat.Text(msgcat.KeyFoldersListCurrent, currentPath))
	} else {
		buf.WriteString(msgcat.Text(msgcat.KeyFoldersListNotPicked))
	}
	if len(paths) > 0 {
		buf.WriteString(msgcat.Text(msgcat.KeyFoldersListHeader))
		for i, path := range paths {
			marker := ""
			if path == currentPath {
				marker = " ✓"
			}
			buf.WriteString(msgcat.Text(msgcat.KeyFoldersListEntry, i+1, path, marker))
		}
		buf.WriteString(msgcat.Text(msgcat.KeyFoldersListSwitchHint))
	} else {
		buf.WriteString(msgcat.Text(msgcat.KeyFoldersListPickHint))
	}
	return buf.String()
}

// buildDirKeyboard builds the buttons of an interactive /dir reply. Button
// labels include the index so they map 1-to-1 to the numbered text list.
func buildDirKeyboard(currentPath string, paths []string) imbot.InlineKeyboardMarkup {
	var rows [][]imbot.InlineKeyboardButton
	for i, path := range paths {
		marker := ""
		if path == currentPath {
			marker = " ✓"
		}
		rows = append(rows, []imbot.InlineKeyboardButton{{
			Text:    msgcat.Text(msgcat.KeyFoldersButtonEntry, i+1, filepath.Base(path), marker),
			Payload: imbot.NewPayload("project", "switch", path),
		}})
	}
	rows = append(rows, []imbot.InlineKeyboardButton{{
		Text:    msgcat.Text(msgcat.KeyFoldersButtonAnother),
		Payload: imbot.NewPayload("action", "bind"),
	}})
	return imbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// handleDirMenu answers the "project" button of an action menu with the /dir
// list. It always runs from a button, so it always has buttons.
func (h *BotHandler) handleDirMenu(hCtx HandlerContext) {
	adapter := NewBotHandlerAdapter(h)
	currentPath, _ := adapter.GetProjectPath(hCtx.ChatID)
	paths, err := adapter.ListChatProjectPaths(hCtx.ChatID)
	if err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersListFailed, err))
		return
	}
	adapter.RememberFolderList(hCtx.ChatID, paths)
	_, err = hCtx.Bot.SendMessage(context.Background(), hCtx.ChatID, &imbot.SendMessageOptions{
		Text:    buildDirText(currentPath, paths),
		Actions: buildDirKeyboard(currentPath, paths).ToActionSet(),
	})
	if err != nil {
		logrus.WithError(err).Error("Failed to send folder list")
	}
}
