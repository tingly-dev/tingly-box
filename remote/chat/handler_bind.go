package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/remote/chat/feature"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// handleProjectSwitch moves the chat to a folder it picked from /dir.
func (h *BotHandler) handleProjectSwitch(hCtx HandlerContext, projectPath string) {
	paths, err := NewBotHandlerAdapter(h).ListChatProjectPaths(hCtx.ChatID)
	if err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersListFailed, err))
		return
	}
	if !slices.Contains(paths, projectPath) {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersStale))
		return
	}
	h.completeBind(hCtx, projectPath)
}

// handleBindInteractive starts an interactive directory browser for binding
func (h *BotHandler) handleBindInteractive(hCtx HandlerContext) {
	// Start from the currently-bound project path so the user lands in a
	// familiar spot; falls back to home when nothing is bound yet.
	currentPath, _ := NewBotHandlerAdapter(h).GetProjectPath(hCtx.ChatID)
	_, err := h.directoryBrowser.StartAt(hCtx.ChatID, currentPath)
	if err != nil {
		logrus.WithError(err).Error("Failed to start directory browser")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersStartBrowserFailed, err))
		return

	}

	logrus.Infof("Bind flow started for chat %s", hCtx.ChatID)

	// Send directory browser
	_, err = feature.SendDirectoryBrowser(h.ctx, hCtx.Bot, h.directoryBrowser, hCtx.ChatID, "")
	if err != nil {
		logrus.WithError(err).Error("Failed to send directory browser")
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersSendBrowserFailed, err))
		return

	}
}

// completeBind moves the chat to a folder (/cd, /dir, the directory browser).
// It reports whether the chat moved, so a caller does not announce success
// after a refusal.
func (h *BotHandler) completeBind(hCtx HandlerContext, projectPath string) bool {
	// A group's folder is shared by every member; changing it is a privileged
	// action regardless of which entry (command, button, typed path) reaches
	// here first.
	if hCtx.Group && !h.privilegedAllowed(hCtx) {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatGroupFolderNeedsPrivileged))
		return false
	}
	// Expand path (handles ~, etc.)
	expandedPath, err := ExpandPath(projectPath)
	if err != nil {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersInvalidPath, err))
		return false

	}

	// Only validate if the path should already exist
	if _, err := os.Stat(expandedPath); err == nil {
		if err := ValidateProjectPath(expandedPath); err != nil {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersValidationFailed, err))
			return false
		}
	}

	if !h.moveChatToFolder(hCtx, expandedPath) {
		return false
	}
	// Remember it for /dir's order; where the chat is now is Projects' to say.
	if err := h.chatStore.RememberFolder(hCtx.ChatID, string(hCtx.Platform), expandedPath, hCtx.SenderID); err != nil {
		logrus.WithError(err).WithField("chatID", hCtx.ChatID).Warn("Failed to remember the chat's folder")
	}
	logrus.Infof("Chat moved to a folder: chat=%s path=%s", hCtx.ChatID, expandedPath)
	h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersMoved, expandedPath))
	return true
}

// handleCustomPathInput handles the user's custom path input
func (h *BotHandler) handleCustomPathInput(hCtx HandlerContext) {
	// The browser's "type a path" state is keyed by chat, so in a group one
	// member can answer a prompt another member opened. Refusing here is a
	// safety net for a direct caller; HandleMessage keeps an ordinary message
	// from a member who may not complete the bind on the normal path, so it is
	// not swallowed and the opener's flow survives. Refusing before the
	// os.Stat below also avoids confirming which host paths exist.
	if hCtx.Group && !h.privilegedAllowed(hCtx) {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyChatGroupFolderNeedsPrivileged))
		return
	}
	// Get current path from browser state
	state := h.directoryBrowser.GetState(hCtx.ChatID)
	currentPath := ""
	if state != nil {
		currentPath = state.CurrentPath
	}

	// Expand path relative to current directory
	var expandedPath string
	input := hCtx.Text()
	if filepath.IsAbs(hCtx.Text()) || strings.HasPrefix(input, "~") {
		// Absolute path or home-relative path
		var err error
		expandedPath, err = ExpandPath(input)
		if err != nil {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersInvalidPath, err))
			return

		}
	} else if currentPath != "" {
		// Relative path - expand relative to current directory
		expandedPath = filepath.Join(currentPath, input)
	} else {
		// No current path, use ExpandPath
		var err error
		expandedPath, err = ExpandPath(hCtx.Text())
		if err != nil {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersInvalidPath, err))
			return

		}
	}

	// Clean the path
	expandedPath = filepath.Clean(expandedPath)

	// Check if path exists
	info, err := os.Stat(expandedPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Path doesn't exist, ask for confirmation to create
			h.handleCreateConfirm(hCtx, expandedPath)
			return

		}
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersCannotAccess, err))
		return
	}

	if !info.IsDir() {
		h.SendText(hCtx, msgcat.Text(msgcat.KeyFoldersNotDirectory))
		return
	}

	// Path exists and is a directory, complete the bind
	if h.completeBind(hCtx, expandedPath) {
		h.directoryBrowser.Clear(hCtx.ChatID)
	}
}
