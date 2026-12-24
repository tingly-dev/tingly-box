package project

import (
	"context"
	"crypto/rand"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
)

// RemoteEventsKey lets the embedding gateway supply passive remote subscriptions.
// The callback signals readiness after upstream headers, then emits prefixed JSON.
const RemoteEventsKey = "projects.remoteEvents"

type RemoteEvents func(ctx context.Context, project string, ready func(), emit func([]byte) bool)

type WatchEventsRequest struct {
	Stream  string `json:"stream"`
	Project string `json:"project"`
	Watch   bool   `json:"watch"`
}

type watchChange struct {
	WatchEventsRequest
	result chan int
}

type detailFrame struct {
	project string
	source  *watch
	data    []byte
	ready   bool
}

type watch struct{ cancel context.CancelFunc }

// The GET handler owns active and is the sole writer to the SSE response.
// PUT handlers hand off changes and wait until the subscription is installed.
type eventStream struct {
	ctx           context.Context
	close         func()
	authorization string
	remote        RemoteEvents
	changes       chan watchChange
	details       chan detailFrame
	active        map[string]*watch
}

func (h *Handler) openStream(c *gin.Context) *eventStream {
	token := rand.Text()
	ctx, cancel := context.WithCancel(c.Request.Context())
	relay, _ := c.Get(RemoteEventsKey)
	remote, _ := relay.(RemoteEvents)
	s := &eventStream{
		ctx: ctx, remote: remote, authorization: c.GetHeader("Authorization"),
		changes: make(chan watchChange), details: make(chan detailFrame),
		active: make(map[string]*watch),
		close:  func() { h.streams.Delete(token); cancel() },
	}
	h.streams.Store(token, s)
	c.Header("X-Projects-Stream", token)
	return s
}

var eventProject = regexp.MustCompile(`^([a-zA-Z0-9_-]+~)?[a-zA-Z0-9_-]+$`)

func (h *Handler) watchEvents(c *gin.Context) {
	var req WatchEventsRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if len(req.Project) > 256 || !eventProject.MatchString(req.Project) {
		apierr.BadRequest(c, "invalid project")
		return
	}
	value, _ := h.streams.Load(req.Stream)
	s, _ := value.(*eventStream)
	if s == nil || s.authorization != c.GetHeader("Authorization") {
		apierr.Message(c, http.StatusGone, "event stream unavailable")
		return
	}
	// Do not stall delivery to other subscribers on a database read.
	if req.Watch && !strings.Contains(req.Project, "~") {
		if _, err := h.svc.Store.GetProject(req.Project); err != nil {
			apierr.Store(c, err, "project")
			return
		}
	}
	change := watchChange{req, make(chan int, 1)}
	select {
	case s.changes <- change:
	case <-s.ctx.Done():
		apierr.Message(c, http.StatusGone, "event stream unavailable")
		return
	case <-c.Request.Context().Done():
		return
	}
	select {
	case status := <-change.result:
		if status == http.StatusOK {
			c.JSON(status, gin.H{"ok": true})
		} else {
			apierr.Message(c, status, "project unavailable")
		}
	case <-s.ctx.Done():
		apierr.Message(c, http.StatusGone, "event stream unavailable")
	case <-c.Request.Context().Done():
	}
}

func (s *eventStream) stop(id string) {
	if sub := s.active[id]; sub != nil {
		sub.cancel()
		delete(s.active, id)
	}
}

func (s *eventStream) apply(h *Handler, change watchChange) {
	id := change.Project
	if !change.Watch {
		s.stop(id)
	}
	if !change.Watch || s.active[id] != nil {
		change.result <- http.StatusOK
		return
	}
	if len(s.active) >= 256 {
		change.result <- http.StatusTooManyRequests
		return
	}
	var events <-chan []byte
	var unsubscribe func()
	if strings.Contains(id, "~") {
		if s.remote == nil {
			change.result <- http.StatusNotFound
			return
		}
	} else {
		events, unsubscribe = h.svc.Hub.SubscribeClipped(id)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	sub := &watch{cancel}
	s.active[id] = sub
	change.result <- http.StatusOK
	go func() {
		send := func(data []byte, ready bool) bool {
			select {
			case s.details <- detailFrame{id, sub, data, ready}:
				return true
			case <-ctx.Done():
				return false
			}
		}
		emit := func(data []byte) bool { return send(data, false) }
		if events == nil {
			s.remote(ctx, id, func() { send(nil, true) }, emit)
			emit(nil) // Only the disconnected project needs to reconnect and catch up.
			return
		}
		defer unsubscribe()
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
	}()
}
