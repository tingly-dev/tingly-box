package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
)

// api talks JSON to a server.
type api struct {
	base string
	http *http.Client
}

func newAPI(base string) *api { return &api{base: strings.TrimRight(base, "/"), http: &http.Client{}} }

func (a *api) do(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return 0, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

// The parts of Projects' API responses the runner reads.
type project struct {
	ID           string `json:"id"`
	MainThreadID string `json:"main_thread_id"`
}

type thread struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	SessionID    string `json:"session_id"`
	Cwd          string `json:"cwd"`
	Status       string `json:"status"`
	Branch       string `json:"branch"`
	CommitsAhead int    `json:"commits_ahead"`
	WaitReason   string `json:"wait_reason"`
}

type event struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
	Payload string `json:"payload"`
}

type projectDetail struct {
	Threads         []thread `json:"threads"`
	CoordinatorBusy bool     `json:"coordinator_busy"`
}

// projects is the user's side of a Projects server.
type projects struct {
	*api
	project project
	// claudeDir is the Claude Code config directory the threads run with.
	claudeDir string
	// forked holds each forked thread's session file as it was when forked:
	// a fork must leave its source session byte for byte.
	forked map[string][]byte
}

func (p *projects) detail(ctx context.Context) (projectDetail, error) {
	var d projectDetail
	_, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID, nil, &d)
	return d, err
}

func (p *projects) threads(ctx context.Context) ([]thread, error) {
	var out struct {
		Threads []thread `json:"threads"`
	}
	_, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID+"/threads", nil, &out)
	return out.Threads, err
}

func (p *projects) events(ctx context.Context, threadID string) ([]event, error) {
	var out struct {
		Events []event `json:"events"`
	}
	_, err := p.do(ctx, http.MethodGet, "/api/v1/projects/threads/"+threadID+"/events", nil, &out)
	return out.Events, err
}

// poll calls f until it reports done, f fails or ctx ends; last describes
// what was seen, for the timeout message.
func poll(ctx context.Context, what string, f func() (done bool, last string, err error)) error {
	last := ""
	for {
		done, seen, err := f()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if seen != "" {
			last = seen
		}
		select {
		case <-ctx.Done():
			if last != "" {
				return fmt.Errorf("timed out waiting for %s (last seen: %s)", what, last)
			}
			return fmt.Errorf("timed out waiting for %s", what)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// thread waits until a thread with this title exists.
func (p *projects) thread(ctx context.Context, title string) (thread, error) {
	var found thread
	err := poll(ctx, "thread "+quote(title), func() (bool, string, error) {
		ths, err := p.threads(ctx)
		if err != nil {
			return false, "", err
		}
		var titles []string
		for _, t := range ths {
			if t.Title == title {
				found = t
				return true, "", nil
			}
			titles = append(titles, quote(t.Title))
		}
		return false, "threads " + strings.Join(titles, ", "), nil
	})
	return found, err
}

func (p *projects) waitStatus(ctx context.Context, title, status string) error {
	t, err := p.thread(ctx, title)
	if err != nil {
		return err
	}
	return poll(ctx, quote(title)+" to be "+status, func() (bool, string, error) {
		var d struct {
			Thread thread `json:"thread"`
		}
		if _, err := p.do(ctx, http.MethodGet, "/api/v1/projects/threads/"+t.ID, nil, &d); err != nil {
			return false, "", err
		}
		return d.Thread.Status == status, "status " + d.Thread.Status, nil
	})
}

// respond waits for the thread's next open request of kind (approval or ask)
// and answers it with body.
func (p *projects) respond(ctx context.Context, title, kind string, body map[string]any) (string, error) {
	t, err := p.thread(ctx, title)
	if err != nil {
		return "", err
	}
	var card event
	err = poll(ctx, "a "+kind+" card in "+quote(title), func() (bool, string, error) {
		var out struct {
			Requests []event `json:"requests"`
		}
		if _, err := p.do(ctx, http.MethodGet, "/api/v1/projects/threads/"+t.ID+"/requests", nil, &out); err != nil {
			return false, "", err
		}
		var kinds []string
		for _, r := range out.Requests {
			if r.Kind == kind {
				card = r
				return true, "", nil
			}
			kinds = append(kinds, r.Kind)
		}
		return false, fmt.Sprintf("open requests %v", kinds), nil
	})
	if err != nil {
		return "", err
	}
	var payload struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal([]byte(card.Payload), &payload); err != nil || payload.RequestID == "" {
		return "", fmt.Errorf("%s card without request_id: %s", kind, card.Payload)
	}
	body["request_id"] = payload.RequestID
	_, err = p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+t.ID+"/respond", body, nil)
	return card.Content, err
}

// card waits for the newest card of kind on the project conversation that
// open says is still open.
func (p *projects) card(ctx context.Context, kind string, open func(payload string) bool) (event, error) {
	var found event
	err := poll(ctx, "a "+kind+" card", func() (bool, string, error) {
		evs, err := p.events(ctx, p.project.MainThreadID)
		if err != nil {
			return false, "", err
		}
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Kind == kind && open(evs[i].Payload) {
				found = evs[i]
				return true, "", nil
			}
		}
		return false, fmt.Sprintf("%d conversation events", len(evs)), nil
	})
	return found, err
}

func (p *projects) startSuggestions(ctx context.Context, indexes []int) (string, error) {
	card, err := p.card(ctx, "suggestions", func(payload string) bool {
		var pl struct {
			Suggestions []struct {
				ThreadID string `json:"thread_id"`
			} `json:"suggestions"`
		}
		if json.Unmarshal([]byte(payload), &pl) != nil {
			return false
		}
		for _, s := range pl.Suggestions {
			if s.ThreadID == "" {
				return true
			}
		}
		return false
	})
	if err != nil {
		return "", err
	}
	_, err = p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+p.project.MainThreadID+"/events/"+card.ID+"/start", map[string]any{"indexes": indexes}, nil)
	return "", err
}

func (p *projects) choose(ctx context.Context, c ChooseAction) (string, error) {
	var question string
	card, err := p.card(ctx, "decision", func(payload string) bool {
		var d struct {
			Question string `json:"question"`
			Chosen   *int   `json:"chosen"`
			Custom   string `json:"custom"`
		}
		if json.Unmarshal([]byte(payload), &d) != nil || d.Chosen != nil || d.Custom != "" {
			return false
		}
		question = d.Question
		return true
	})
	if err != nil {
		return "", err
	}
	_, err = p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+p.project.MainThreadID+"/events/"+card.ID+"/choose", map[string]any{"index": c.Option, "custom": c.Custom}, nil)
	return question, err
}

// memory is every project memory file, concatenated.
func (p *projects) memory(ctx context.Context) (string, error) {
	var list struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if _, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID+"/memory", nil, &list); err != nil {
		return "", err
	}
	var all strings.Builder
	for _, f := range list.Files {
		var file struct {
			Content string `json:"content"`
		}
		if _, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID+"/memory/"+url.PathEscape(f.Name), nil, &file); err != nil {
			return "", err
		}
		all.WriteString(file.Content + "\n")
	}
	return all.String(), nil
}

// settle waits until the coordinator and every thread are idle.
func (p *projects) settle(ctx context.Context) error {
	return poll(ctx, "the project to settle", func() (bool, string, error) {
		d, err := p.detail(ctx)
		if err != nil {
			return false, "", err
		}
		var busy []string
		if d.CoordinatorBusy {
			busy = append(busy, "coordinator")
		}
		for _, t := range d.Threads {
			if t.Status == "working" {
				busy = append(busy, quote(t.Title))
			}
		}
		return len(busy) == 0, "busy: " + strings.Join(busy, ", "), nil
	})
}

// model is the driver's side of the vmodel script.
type model struct {
	*api
	id string
}

// wait waits until a step was served or reached on the model side.
func (m *model) wait(ctx context.Context, what, step string, timeout time.Duration) error {
	q := url.Values{"step": {step}, "timeout": {timeout.String()}}
	_, err := m.do(ctx, http.MethodGet, "/_vmodel/scripts/"+url.PathEscape(m.id)+"/"+what+"?"+q.Encode(), nil, nil)
	return err
}

func (m *model) signal(ctx context.Context, name string) error {
	_, err := m.do(ctx, http.MethodPost, "/_vmodel/scripts/"+url.PathEscape(m.id)+"/signals/"+url.PathEscape(name), nil, nil)
	return err
}

// ScriptReport is the part of the vmodel script report the runner shows.
type ScriptReport struct {
	OK       bool `json:"ok"`
	Requests int  `json:"requests"`
	Failures []struct {
		Kind, Track, Step, Detail string
		Seq                       int
	} `json:"failures"`
	Warnings []struct {
		Kind, Track, Step, Detail string
		Seq                       int
	} `json:"warnings"`
	Tracks []struct {
		Name      string   `json:"name"`
		Bound     bool     `json:"bound"`
		Served    []string `json:"served"`
		Remaining []string `json:"remaining"`
	} `json:"tracks"`
}

func (m *model) finish(ctx context.Context) (*ScriptReport, error) {
	var r ScriptReport
	_, err := m.do(ctx, http.MethodPost, "/_vmodel/scripts/"+url.PathEscape(m.id)+"/finish", nil, &r)
	return &r, err
}

// runSchedule runs the project's newest schedule now and says its prompt.
func (p *projects) runSchedule(ctx context.Context) (string, error) {
	var list struct {
		Schedules []struct {
			ID        string    `json:"id"`
			Prompt    string    `json:"prompt"`
			CreatedAt time.Time `json:"created_at"`
		} `json:"schedules"`
	}
	if _, err := p.do(ctx, http.MethodGet, "/api/v1/projects/"+p.project.ID+"/schedules", nil, &list); err != nil {
		return "", err
	}
	if len(list.Schedules) == 0 {
		return "", errors.New("the project has no schedule to run")
	}
	newest := list.Schedules[0]
	for _, s := range list.Schedules[1:] {
		if s.CreatedAt.After(newest.CreatedAt) {
			newest = s
		}
	}
	_, err := p.do(ctx, http.MethodPost, "/api/v1/projects/"+p.project.ID+"/schedules/"+newest.ID+"/run", nil, nil)
	return newest.Prompt, err
}

// threadAction posts a thread's button (stop, retry) by its title.
func (p *projects) threadAction(ctx context.Context, title, action string) error {
	t, err := p.thread(ctx, title)
	if err != nil {
		return err
	}
	_, err = p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+t.ID+"/"+action, nil, nil)
	return err
}

// setThread changes what a thread launches with, as the page's model and
// permission-mode pickers do, by its title.
func (p *projects) setThread(ctx context.Context, set SetAction) error {
	t, err := p.thread(ctx, set.Thread)
	if err != nil {
		return err
	}
	if set.Model != "" {
		if _, err := p.do(ctx, http.MethodPut, "/api/v1/projects/threads/"+t.ID+"/model", map[string]string{"model": set.Model}, nil); err != nil {
			return err
		}
	}
	if set.PermissionMode != "" {
		if _, err := p.do(ctx, http.MethodPut, "/api/v1/projects/threads/"+t.ID+"/permission-mode", map[string]string{"permission_mode": set.PermissionMode}, nil); err != nil {
			return err
		}
	}
	return nil
}

// filesShown checks that a Files list (a thread's or the project's) names
// each of want.
func (p *projects) filesShown(ctx context.Context, path, where string, want []string) []string {
	var out struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if _, err := p.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return []string{err.Error()}
	}
	have := map[string]bool{}
	for _, f := range out.Files {
		have[f.Name] = true
	}
	var fails []string
	for _, name := range want {
		if !have[name] {
			fails = append(fails, fmt.Sprintf("%s lists no sent file %s (has %d)", where, name, len(out.Files)))
		}
	}
	return fails
}

// fork forks the thread titled title (the thread menu's Fork), after
// keeping its session file to check later that the fork left it alone.
func (p *projects) fork(ctx context.Context, title string) (string, error) {
	t, err := p.thread(ctx, title)
	if err != nil {
		return "", err
	}
	path := session.FindFile(p.claudeDir, t.Cwd, t.SessionID)
	if path == "" {
		return "", fmt.Errorf("no session file for %s under %s", t.SessionID, p.claudeDir)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var fork thread
	if _, err := p.do(ctx, http.MethodPost, "/api/v1/projects/threads/"+t.ID+"/fork", nil, &fork); err != nil {
		return "", err
	}
	if p.forked == nil {
		p.forked = map[string][]byte{}
	}
	p.forked[path] = before
	return "forked as " + quote(fork.Title), nil
}

// forkedSessionsUnchanged says which forked sources' session files changed
// since they were forked.
func (p *projects) forkedSessionsUnchanged() []string {
	var fails []string
	for path, before := range p.forked {
		now, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(now, before) {
			fails = append(fails, fmt.Sprintf("the forked session %s changed (%v)", path, err))
		}
	}
	return fails
}
