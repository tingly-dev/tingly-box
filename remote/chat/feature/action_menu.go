// Package feature holds the remote-control chat features (action menu, bind
// flow, directory browser) that sit on top of imbot.
//
// This file builds the action menus and confirmation keyboards. Everything in
// it is platform-neutral — it goes through imbot's keyboard and card builders
// and never names a platform. It used to be called telegram_keyboard.go, which
// misdescribed it: the Telegram coupling lives at the call sites that render
// these into a Telegram payload, not here.
package feature

import (
	"time"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// BindFlowState represents the state of an ongoing bind flow.
//
// It used to also cache the directory listing, because a button could not
// carry a path: Telegram's 64-byte callback_data forced the browser to send
// array indices and resolve them here. Payload segments carry the path itself
// now, so the snapshot — and the class of bug where a stale index resolved
// against a re-listed directory — is gone.
type BindFlowState struct {
	ChatID       string
	CurrentPath  string
	Page         int
	PageSize     int
	MessageID    string // Message ID to edit
	ExpiresAt    time.Time
	WaitingInput bool   // Waiting for custom path input
	PromptMsgID  string // Prompt message ID for cleanup
}

// BuildActionKeyboard builds the inline keyboard for actions (Clear/Bind)
func BuildActionKeyboard() *imbot.KeyboardBuilder {
	return imbot.NewKeyboardBuilder().
		AddRow(
			imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonClear), "action", "clear"),
			imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonCd), "action", "bind"),
			imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonProject), "action", "project"),
		)
}

// BuildCancelKeyboard builds a simple cancel keyboard
func BuildCancelKeyboard() *imbot.KeyboardBuilder {
	return imbot.NewKeyboardBuilder().
		AddRow(imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonCancel), "bind", "cancel"))
}

// BuildCreateConfirmKeyboard builds the confirmation keyboard for creating a directory
func BuildCreateConfirmKeyboard(path string) (*imbot.KeyboardBuilder, string) {
	kb := imbot.NewKeyboardBuilder().
		AddRow(
			imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonCreate), "bind", "create", path),
			imbot.ActionButton(msgcat.Text(msgcat.KeyFoldersButtonCancel), "bind", "cancel"),
		)

	text := msgcat.Text(msgcat.KeyFoldersCreateConfirm, path)
	return kb, text
}
