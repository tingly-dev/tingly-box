package db

import (
	"fmt"
	"sync"
	"testing"

	"github.com/tingly-dev/tingly-box/remote/bot"
)

// Chat operations from IM (whitelist, pairing, binding a folder, disabling a
// chat) are read-then-write transactions on tingly.db, which every proxied
// request also writes to. Such a transaction must wait for a competing writer
// instead of failing with "database is locked": SQLite never retries a
// deferred transaction that has to upgrade from reader to writer after another
// writer committed, whatever the busy timeout. OpenSQLite therefore begins
// transactions as writers (_txlock=immediate), as Projects does.
func TestConcurrentChatMutationsWaitForWriters(t *testing.T) {
	dir := t.TempDir()
	// Two handles on one file, like the server and a `tingly-box bot` CLI
	// command; each pool also opens several connections of its own.
	stores := []*RemoteChatStore{openChatStoreAt(t, dir), openChatStoreAt(t, dir)}

	const workers, rounds = 8, 30
	errs := make(chan error, workers*rounds)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			s := stores[w%len(stores)]
			for i := 0; i < rounds; i++ {
				chatID := fmt.Sprintf("chat-%d", i%4)
				switch i % 3 {
				case 0:
					errs <- s.AddToWhitelist(chatID, "feishu", "op")
				case 1:
					errs <- s.RememberFolder(chatID, "feishu", fmt.Sprintf("/w/%d", w), "owner")
				default:
					errs <- s.UpdateChat(chatID, func(c *bot.Chat) { c.Disabled = !c.Disabled })
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
