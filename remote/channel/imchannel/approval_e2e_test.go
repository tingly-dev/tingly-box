package imchannel

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly/testenv"
	"github.com/tingly-dev/tingly-box/remote/ask"
)

// TestIMPrompterSendsAnOversizedApprovalWhole drives a real imbot bot (the
// in-process tingly platform): a Bash permission request longer than the
// platform's limit arrives as several messages, the whole command in order,
// the buttons on the last; approving restates that last message only.
func TestIMPrompterSendsAnOversizedApprovalWhole(t *testing.T) {
	env := testenv.NewTestEnv(t)
	botUUID := env.BotUUID()
	chat := env.NewUser("alice").OpenDM(botUUID)
	p := NewIMPrompter(env.Manager())

	command := oversizedCommand("tingly")
	req := ask.Request{
		ID: "req-big", Type: ask.TypePermission, ChatID: chat.ChatID, Platform: "tingly", BotUUID: botUUID,
		ToolName: "Bash", Input: map[string]any{"command": command},
	}
	done := make(chan ask.Result, 1)
	go func() {
		res, err := p.Prompt(context.Background(), req)
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()

	limit := imbot.GetPlatformCapabilities("tingly").TextLimit
	var got strings.Builder
	var last *testenv.OutEvent
	for last == nil || len(last.Buttons) == 0 {
		ev := chat.WaitAnySend(5 * time.Second)
		if n := utf8.RuneCountInString(ev.Text); n > limit {
			t.Fatalf("a message of %d characters is over the %d limit", n, limit)
		}
		if last != nil && len(last.Buttons) > 0 {
			t.Fatal("buttons on a message before the last")
		}
		got.WriteString(ev.Text + "\n")
		last = ev
	}
	if !strings.Contains(content(got.String()), content(command)) {
		t.Fatal("the chat did not get the whole command")
	}

	if err := p.SubmitDecision("req-big", true, false, "ok"); err != nil {
		t.Fatal(err)
	}
	if res := <-done; !res.Approved {
		t.Fatalf("result = %+v", res)
	}
	edit := chat.WaitRestate(last.MessageID, 5*time.Second)
	if utf8.RuneCountInString(edit.Text) > limit || !strings.Contains(edit.Text, "Approved") {
		t.Fatalf("restate = %d characters, %q…", utf8.RuneCountInString(edit.Text), edit.Text[max(0, len(edit.Text)-80):])
	}
}
