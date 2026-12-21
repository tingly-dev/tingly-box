package feishu

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	larkcard "github.com/larksuite/oapi-sdk-go/v3/card"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	larkapplication "github.com/larksuite/oapi-sdk-go/v3/service/application/v6"
	"github.com/tingly-dev/tingly-box/imbot/core"
)

func menuTestBot() (*Bot, chan core.Message) {
	b := &Bot{BaseBot: core.NewBaseBot(&core.Config{Platform: core.PlatformFeishu}), domain: DomainFeishu}
	received := make(chan core.Message, 4)
	b.OnMessage(func(m core.Message) { received <- m })
	return b, received
}

func menuEvent(eventID, key, userID, openID string) *larkapplication.P2BotMenuV6 {
	id := &larkapplication.UserId{}
	if userID != "" {
		id.UserId = &userID
	}
	if openID != "" {
		id.OpenId = &openID
	}
	return &larkapplication.P2BotMenuV6{
		EventV2Base: &larkevent.EventV2Base{Header: &larkevent.EventHeader{EventID: eventID, EventType: "application.bot.menu_v6"}},
		Event: &larkapplication.P2BotMenuV6Data{
			Operator: &larkapplication.Operator{OperatorId: id},
			EventKey: &key,
		},
	}
}

func nextMessage(t *testing.T, ch chan core.Message) (core.Message, bool) {
	t.Helper()
	select {
	case m := <-ch:
		return m, true
	case <-time.After(200 * time.Millisecond):
		return core.Message{}, false
	}
}

// A menu click is the command its key names, typed in the clicking user's
// one-to-one chat, named by user_id like that chat's messages.
func TestBotMenuEmitsCommandInDirectChat(t *testing.T) {
	b, received := menuTestBot()
	if err := b.handleBotMenu(context.Background(), menuEvent("ev-1", "cmd:project", "u123", "ou_abc")); err != nil {
		t.Fatal(err)
	}
	m, ok := nextMessage(t, received)
	if !ok {
		t.Fatal("menu click was not emitted")
	}
	if got := m.GetReplyTarget(); got != "u123" {
		t.Errorf("chat = %q, want the user_id", got)
	}
	if m.Sender.ID != "u123" {
		t.Errorf("sender = %q, want the user_id", m.Sender.ID)
	}
	if m.IsGroupMessage() {
		t.Error("menu click read as a group message")
	}
	tc, ok := m.Content.(*core.TextContent)
	if !ok || tc.Text != "/project" {
		t.Errorf("content = %#v, want text /project", m.Content)
	}
	if m.Metadata["via"] != "menu" {
		t.Errorf("via = %v, want menu", m.Metadata["via"])
	}
	if m.ID != "" {
		t.Errorf("message id = %q; a menu click has no message to react to", m.ID)
	}
}

// Without the user_id scope the chat is named by open_id, as messages are.
func TestBotMenuFallsBackToOpenID(t *testing.T) {
	b, received := menuTestBot()
	_ = b.handleBotMenu(context.Background(), menuEvent("ev-1", "cmd:status", "", "ou_abc"))
	m, ok := nextMessage(t, received)
	if !ok || m.GetReplyTarget() != "ou_abc" {
		t.Fatalf("chat = %q (emitted %v), want the open_id", m.GetReplyTarget(), ok)
	}
}

func TestMenuCommandScope(t *testing.T) {
	for _, name := range []string{"project", "session", "new", "stop", "status", "dir", "help"} {
		if got, ok := menuCommand("cmd:" + name); !ok || got != name {
			t.Errorf("missing menu command %s", name)
		}
	}
	for _, key := range []string{"cmd:btw", "cmd:clear", "cmd:yolo", "cmd:cc", "cmd:unknown"} {
		if _, ok := menuCommand(key); ok {
			t.Errorf("unexpected menu command %s", key)
		}
	}
}

func TestBotMenuIgnoresOtherKeys(t *testing.T) {
	for _, key := range []string{"", "project", "cmd:", "cmd:Project", "cmd:btw hello", "cmd:/new", "cmd:new;stop", "url:https://x"} {
		b, received := menuTestBot()
		_ = b.handleBotMenu(context.Background(), menuEvent("ev-1", key, "u123", ""))
		if m, ok := nextMessage(t, received); ok {
			t.Errorf("key %q emitted %#v", key, m.Content)
		}
	}
}

func TestBotMenuDropsEventWithoutOperator(t *testing.T) {
	b, received := menuTestBot()
	_ = b.handleBotMenu(context.Background(), menuEvent("ev-1", "cmd:new", "", ""))
	_ = b.handleBotMenu(context.Background(), nil)
	_ = b.handleBotMenu(context.Background(), &larkapplication.P2BotMenuV6{})
	if m, ok := nextMessage(t, received); ok {
		t.Fatalf("emitted %#v for an event without an operator", m)
	}
}

// A redelivered event must not run its command twice.
func TestBotMenuDeduplicatesEventID(t *testing.T) {
	b, received := menuTestBot()
	_ = b.handleBotMenu(context.Background(), menuEvent("ev-1", "cmd:stop", "u123", ""))
	_ = b.handleBotMenu(context.Background(), menuEvent("ev-1", "cmd:stop", "u123", ""))
	_ = b.handleBotMenu(context.Background(), menuEvent("ev-2", "cmd:stop", "u123", ""))
	count := 0
	for {
		if _, ok := nextMessage(t, received); !ok {
			break
		}
		count++
	}
	if count != 2 {
		t.Fatalf("emitted %d messages, want 2 (ev-1 once, ev-2 once)", count)
	}
}

func TestMenuEventSeenForgetsAfterTTL(t *testing.T) {
	var s menuEventSeen
	now := time.Now()
	if !s.first("a", now) || s.first("a", now.Add(time.Minute)) {
		t.Fatal("second sighting within the TTL counted as first")
	}
	if !s.first("a", now.Add(menuEventTTL+time.Second)) {
		t.Fatal("sighting after the TTL did not count as first")
	}
	if !s.first("", now) || !s.first("", now) {
		t.Fatal("an empty id must never be treated as a duplicate")
	}
}

// Every card we send must be a shared card: Feishu patches a sent card only
// when the old and the new card both set update_multi.
func TestCardsDeclareUpdateMulti(t *testing.T) {
	set := &core.ActionSet{Rows: [][]core.Action{{{Label: "Yes", Payload: core.NewPayload("perm", "allow", "r1")}}}}
	cards := map[string]string{}

	s, err := buildActionCard("Allow?", set, "oc_chat").String()
	if err != nil {
		t.Fatal(err)
	}
	cards["action card"] = s

	s, err = buildActionCard("Allowed", nil, "oc_chat").String()
	if err != nil {
		t.Fatal(err)
	}
	cards["restated card without buttons"] = s

	s, err = RenderCard(core.Card{ID: "c1", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	cards["rendered card"] = s

	for name, raw := range cards {
		var card struct {
			Config *larkcard.MessageCardConfig `json:"config"`
		}
		if err := json.Unmarshal([]byte(raw), &card); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if card.Config == nil || card.Config.UpdateMulti_ == nil || !*card.Config.UpdateMulti_ {
			t.Errorf("%s does not set update_multi: %s", name, raw)
		}
	}
}
