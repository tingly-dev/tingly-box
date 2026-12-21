package chat

import (
	"context"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// One live picker per DM. Keep it separate from numbered /project replies:
// ambiguous searches can renumber those without changing a button's meaning.
type projectCard struct {
	messageID string
	place     agent.ChatPlace
	offered   map[string]bool
}

func (h *BotHandler) sendProjectCard(c HandlerContext, place agent.ChatPlace, choices []agent.ProjectChoice) bool {
	card := projectCard{place: place, offered: make(map[string]bool)}
	actions := imbot.NewActionSet()
	text := msgcat.Text(msgcat.KeyChatProjectChoose)
	// Keep the full /p order. Tapping the checked item must not consume the picker.
	for i, p := range choices {
		name := p.Name
		if p.Starred {
			name = "★ " + name
		}
		label := strings.TrimSpace(msgcat.Text(msgcat.KeyChatProjectListEntry, i+1, name, ""))
		if p.ID == place.ProjectID {
			text = msgcat.Text(msgcat.KeyChatProjectCurrent, label) + "\n" + text
			label += " ✓"
		} else {
			card.offered[p.ID] = true
		}
		actions.AddRow(imbot.Action{Label: label, Payload: imbot.NewPayload("project", "choose", p.ID)})
	}
	if actions.IsEmpty() {
		return false
	}
	result, err := c.Bot.SendMessage(context.Background(), c.ChatID, &imbot.SendMessageOptions{Text: text, Actions: actions})
	if err != nil || result == nil || result.MessageID == "" {
		return false
	}
	card.messageID = result.MessageID
	h.projectListsMu.Lock()
	defer h.projectListsMu.Unlock()
	if h.projectCards == nil {
		h.projectCards = make(map[string]projectCard)
	}
	h.projectCards[c.ChatID] = card
	return true
}

// project:choose uses the same picker permission as /project. The older
// project:switch payload is a folder path and must never handle these IDs.
func (h *BotHandler) chooseProject(c HandlerContext, id string) {
	if c.Platform != imbot.PlatformFeishu || !c.IsDirect() || c.SenderID != c.ChatID || c.MessageID == "" || id == "" {
		return
	}
	if h.handleInboundGate(c) || !h.projectsOn() {
		return
	}
	if h.startAllowed != nil && !h.startAllowed(c.Platform, c.BotUUID, c.ChatID, c.SenderID, false) {
		return
	}

	// Claim the exact card once, before any I/O. A second press must not
	// rebind, even if the original PATCH failed or is still in flight.
	h.projectListsMu.Lock()
	card := h.projectCards[c.ChatID]
	if card.messageID != c.MessageID || !card.offered[id] {
		h.projectListsMu.Unlock()
		return
	}
	delete(h.projectCards, c.ChatID)
	h.projectListsMu.Unlock()

	reply := h.applyProjectChoice(h.chatRef(c), card.place, id)
	message := imbot.MessageRef{ChatID: c.ChatID, MessageID: c.MessageID}
	if !imbot.RestateOrIgnore(context.Background(), c.Bot, message, imbot.RestateOptions{Text: reply}) {
		h.SendText(c, reply)
	}
}

func (h *BotHandler) applyProjectChoice(ref agent.ChatRef, original agent.ChatPlace, id string) string {
	place, err := h.projectRouter.Place(ref)
	if err != nil {
		return msgcat.Text(msgcat.KeyChatSwitchProjectFailed, err)
	}
	if place != original {
		return msgcat.Text(msgcat.KeyChatProjectStale)
	}
	choices, err := h.projectRouter.Projects()
	if err != nil {
		return msgcat.Text(msgcat.KeyChatListProjectsFailed, err)
	}
	for _, p := range choices {
		if p.ID == id {
			return h.switchProjectReply(ref, p)
		}
	}
	return msgcat.Text(msgcat.KeyChatProjectStale)
}
