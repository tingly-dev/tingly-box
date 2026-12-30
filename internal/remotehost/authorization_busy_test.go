package remotehost_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

// Every inbound message writes to tingly.db before it is routed: the gate
// records the sender and discovers the chat. A store error there claims the
// message with only a warning in the log, so the chat sees nothing happen.
// This is what "I bound a chat and my messages have no effect" looked like:
// the first messages of newly bound chats raced other writers (usage rows,
// other chats) and lost with "database is locked". With transactions that
// begin as writers they wait their turn, and every message gets through.
func TestAuthorizationGateLetsNewChatsThroughWhileOthersWrite(t *testing.T) {
	sm, setting, _ := directAuthorizationFixture(t)
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, nil)
	platform := imbot.Platform(setting.Platform)

	const chats, writers, rounds = 12, 4, 30
	var wg sync.WaitGroup
	writeErrs := make(chan error, writers*rounds)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				writeErrs <- sm.RemoteChats().RememberFolder(fmt.Sprintf("other-%d", w), "feishu", fmt.Sprintf("/w/%d", i), "owner")
			}
		}(w)
	}
	dropped := make(chan string, chats)
	for c := 0; c < chats; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			sender := fmt.Sprintf("user-%d", c)
			msg := imbot.Message{
				Sender:    imbot.Sender{ID: sender, DisplayName: sender},
				Recipient: imbot.Recipient{ID: "direct-" + sender},
				ChatType:  imbot.ChatTypeDirect,
				Content:   imbot.NewTextContent("hello"),
			}
			if gate(msg, platform, setting.UUID) {
				dropped <- sender
			}
		}(c)
	}
	wg.Wait()
	close(writeErrs)
	close(dropped)
	for err := range writeErrs {
		require.NoError(t, err)
	}
	var lost []string
	for s := range dropped {
		lost = append(lost, s)
	}
	require.Empty(t, lost, "messages from new chats were dropped by the gate")
}
