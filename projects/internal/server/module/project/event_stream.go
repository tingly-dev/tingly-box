package project

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
)

// The embedding gateway supplies remote events without exposing its credentials.
const RemoteEventsKey = "projects.remoteEvents"

type RemoteEvents func(ctx context.Context, project string, ready func(), emit func([]byte) bool)

// An empty project selects the sidebar. Its events still carry their own project_id.
type EventWatch struct {
	Project string `json:"project"`
	Watch   bool   `json:"watch"`
}
type EventFrame struct {
	Project string          `json:"project"`
	State   string          `json:"state,omitempty"`
	Event   json.RawMessage `json:"event,omitempty"`
}

var eventProject = regexp.MustCompile(`^([a-zA-Z0-9_-]{1,64}~)?[a-zA-Z0-9_-]+$`)

type delivery struct {
	ctx   context.Context
	frame EventFrame
}

// One reader handles commands and pong frames. The writer owns subscriptions
// and skips queued messages from a previous watch of the same project.
func (h *Handler) events(c *gin.Context) {
	opts := &websocket.AcceptOptions{Subprotocols: []string{"projects.v1"}}
	if c.GetBool(DirectoryAuthenticatedKey) {
		opts.OriginPatterns = []string{"wails://localhost", "http://wails.localhost", "https://wails.localhost"}
	}
	conn, err := websocket.Accept(c.Writer, c.Request, opts)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1024)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	commands := make(chan EventWatch, 256)
	go func() {
		defer cancel()
		for {
			var cmd EventWatch
			if wsjson.Read(ctx, conn, &cmd) != nil {
				return
			}
			select {
			case commands <- cmd:
			default:
				return // never block pong processing behind a flooding peer
			}
		}
	}()
	relay, _ := c.Get(RemoteEventsKey)
	remote, _ := relay.(RemoteEvents)
	active := map[string]context.CancelFunc{}
	frames := make(chan delivery)
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		var frame EventFrame
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deadline, stop := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(deadline)
			stop()
			if err != nil {
				return
			}
			continue
		case cmd := <-commands:
			id := cmd.Project
			if stop := active[id]; stop != nil {
				if !cmd.Watch {
					stop()
					delete(active, id)
				}
				continue
			}
			if !cmd.Watch {
				continue
			}
			if len(active) >= 256 || (id != "" && !eventProject.MatchString(id)) {
				frame = EventFrame{Project: id, State: "detached"}
			} else {
				sub, stop := context.WithCancel(ctx)
				active[id] = stop
				go h.watch(sub, id, remote, frames)
				continue
			}
		case msg := <-frames:
			if msg.ctx.Err() != nil {
				continue
			}
			frame = msg.frame
			if frame.State == "detached" {
				active[frame.Project]()
				delete(active, frame.Project)
			}
		}
		deadline, stop := context.WithTimeout(ctx, 10*time.Second)
		err := wsjson.Write(deadline, conn, frame)
		stop()
		if err != nil {
			return
		}
	}
}

func (h *Handler) watch(ctx context.Context, id string, remote RemoteEvents, frames chan<- delivery) {
	send := func(state string, data []byte) bool {
		select {
		case frames <- delivery{ctx, EventFrame{Project: id, State: state, Event: data}}:
			return true
		case <-ctx.Done():
			return false
		}
	}
	ready := func() { send("ready", nil) }
	emit := func(data []byte) bool { return send("", data) }
	if strings.Contains(id, "~") {
		if remote != nil {
			remote(ctx, id, ready, emit)
		}
		send("detached", nil)
		return
	}
	var events <-chan []byte
	var leave func()
	if id == "" {
		events, leave = h.svc.Hub.Subscribe(rt.AllProjects)
	} else {
		if _, err := h.svc.Store.GetProject(id); err != nil {
			send("detached", nil)
			return
		}
		events, leave = h.svc.Hub.SubscribeClipped(id)
	}
	defer leave()
	ready()
	if id == "" && remote != nil {
		go remote(ctx, id, func() {}, emit)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-events:
			if !emit(data) {
				return
			}
		}
	}
}
