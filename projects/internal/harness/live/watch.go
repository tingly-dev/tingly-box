package live

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

// watcher reads the project's live events for the whole run: what only goes
// out on the stream (a next-prompt suggestion) is checked from here.
type watcher struct {
	mu   sync.Mutex
	next []string
}

// watch subscribes to /projects/{id}/events until ctx ends. A stream that
// cannot be opened leaves the watcher empty; expectations on it then fail
// and say what was seen.
func (p *projects) watch(ctx context.Context) *watcher {
	w := &watcher{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/v1/projects/"+p.project.ID+"/events", nil)
	if err != nil {
		return w
	}
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok {
				continue
			}
			var ev struct {
				Type string `json:"type"`
				Data struct {
					Text string `json:"text"`
				} `json:"data"`
			}
			if json.Unmarshal([]byte(data), &ev) == nil && ev.Type == "next_prompt" && ev.Data.Text != "" {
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
