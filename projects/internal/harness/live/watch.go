package live

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	projectmod "github.com/tingly-dev/tingly-box/projects/internal/server/module/project"
)

// watcher reads the project's live events for the whole run: what only goes
// out on the stream (a next-prompt suggestion) is checked from here.
type watcher struct {
	mu   sync.Mutex
	next []string
}

// watch subscribes to /projects/events until ctx ends. A stream that
// cannot be opened leaves the watcher empty; expectations on it then fail
// and say what was seen.
func (p *projects) watch(ctx context.Context) *watcher {
	w := &watcher{}
	go func() {
		conn, _, err := websocket.Dial(ctx, p.base+"/api/v1/projects/events", nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(16 << 20)
		if wsjson.Write(ctx, conn, projectmod.EventWatch{Project: p.project.ID, Watch: true}) != nil {
			return
		}
		for {
			var frame projectmod.EventFrame
			if wsjson.Read(ctx, conn, &frame) != nil {
				return
			}
			var ev struct {
				Type string `json:"type"`
				Data struct {
					Text string `json:"text"`
				} `json:"data"`
			}
			if json.Unmarshal(frame.Event, &ev) == nil && ev.Type == "next_prompt" && ev.Data.Text != "" {
				w.mu.Lock()
				w.next = append(w.next, ev.Data.Text)
				w.mu.Unlock()
			}
		}
	}()
	return w
}

func (w *watcher) suggested(want string) bool {
	for _, s := range w.suggestions() {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

func (w *watcher) suggestions() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.next...)
}
