package chat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

type pickerBot struct {
	imbot.Bot
	sent  []*imbot.SendMessageOptions
	edits []imbot.RestateOptions
	ref   imbot.MessageRef
}

func (b *pickerBot) SendMessage(_ context.Context, _ string, o *imbot.SendMessageOptions) (*imbot.SendResult, error) {
	b.sent = append(b.sent, o)
	return &imbot.SendResult{MessageID: "om_card"}, nil
}
func (b *pickerBot) Restate(_ context.Context, ref imbot.MessageRef, o imbot.RestateOptions) error {
	b.ref = ref
	b.edits = append(b.edits, o)
	return nil
}

type pickerRouter struct {
	ProjectRouter
	place    agent.ChatPlace
	items    []agent.ProjectChoice
	switched []string
	ref      agent.ChatRef
}

func (r *pickerRouter) Enabled() bool                                { return true }
func (r *pickerRouter) Projects() ([]agent.ProjectChoice, error)     { return r.items, nil }
func (r *pickerRouter) Place(agent.ChatRef) (agent.ChatPlace, error) { return r.place, nil }
func (r *pickerRouter) ToProject(ref agent.ChatRef, id string) error {
	r.ref = ref
	r.switched = append(r.switched, id)
	return nil
}

func TestFeishuProjectPicker(t *testing.T) {
	for _, scenario := range []string{"switch", "denied", "deleted", "unbound", "wrong card", "wrong actor", "unpaired", "typed"} {
		t.Run(scenario, func(t *testing.T) {
			r := &pickerRouter{place: agent.ChatPlace{Bound: true, ProjectID: "a"}, items: []agent.ProjectChoice{{ID: "a", Name: "Alpha", Starred: true}, {ID: "b", Name: "Beta", Starred: true}, {ID: "c", Name: "Gamma"}}}
			b := new(pickerBot)
			pairing := false
			h := &BotHandler{projectRouter: r, chatStore: bot.NewMemoryChatStore(), botSetting: bot.BotSetting{UUID: "bot", RequirePairing: &pairing}}
			c := HandlerContext{Platform: imbot.PlatformFeishu, Bot: b, BotUUID: "bot", ChatID: "ou_a", SenderID: "ou_a"}
			h.projectDirectory(c, "")
			require.Len(t, b.sent, 1)
			require.Contains(t, b.sent[0].Text, "1. ★ Alpha")
			buttons := b.sent[0].Actions.Flatten()
			require.Len(t, buttons, 3)
			require.Equal(t, "3. Gamma", buttons[2].Label)
			require.Equal(t, "2. ★ Beta", buttons[1].Label)
			require.Equal(t, "b", buttons[1].Payload.Arg(2))
			msg := core.NewMessageBuilder(c.Platform).WithSender(c.ChatID, "", "").
				WithRecipient(c.ChatID, string(imbot.ChatTypeDirect), "").
				WithID("om_card").WithPayload(buttons[0].Payload).Build()
			h.handleCallbackQuery(b, c.BotUUID, c.ChatID, *msg)
			require.Equal(t, "1. ★ Alpha ✓", buttons[0].Label)
			require.Empty(t, r.switched)
			require.Empty(t, b.edits)
			msg.Payload = buttons[1].Payload
			switch scenario {
			case "switch":
				r.items = []agent.ProjectChoice{r.items[2], r.items[0], r.items[1]}
			case "denied":
				h.startAllowed = func(imbot.Platform, string, string, string, bool) bool { return false }
			case "deleted":
				r.items = r.items[:1]
			case "unbound":
				r.place = agent.ChatPlace{}
			case "wrong actor":
				msg.Sender.ID = "ou_other"
			case "wrong card":
				msg.ID = "om_other"
			case "unpaired":
				pairing = true
			case "typed":
				h.projectDirectory(c, "2")
				require.Equal(t, []string{"b"}, r.switched)
				return
			}
			for range 2 {
				h.handleCallbackQuery(b, c.BotUUID, c.ChatID, *msg)
			}
			if scenario == "deleted" || scenario == "unbound" {
				require.Len(t, b.edits, 1)
				require.Contains(t, b.edits[0].Text, "out of date")
			}
			if scenario != "switch" {
				require.Empty(t, r.switched)
				return
			}
			require.Equal(t, []string{"b"}, r.switched)
			require.Equal(t, c.ChatID, r.ref.ChatID)
			require.Equal(t, c.SenderID, r.ref.ActorID)
			require.Equal(t, imbot.MessageRef{ChatID: c.ChatID, MessageID: msg.ID}, b.ref)
			require.Len(t, b.edits, 1)
			require.Contains(t, b.edits[0].Text, "Beta")
			require.Nil(t, b.edits[0].Actions)
			require.Len(t, b.sent, 1)
		})
	}
}
