package project

import (
	"encoding/json"
	"sync"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// AllProjects subscribes to every project's events (the sidebar's stream); it
// carries thread, project, coordinator, binding and schedule events, but neither streamed
// coordinator text nor thread transcript entries (tool results and payloads,
// which only the project's own stream needs).
const AllProjects = "*"

// Event types pushed to a project's SSE stream.
const (
	EventMessageDelta      = "message_delta" // streamed coordinator text
	EventThreadModelsReset = "thread_models_reset"
	EventThread            = "thread"       // a thread changed
	EventThreadEvent       = "thread_event" // a thread transcript entry was added or changed (the project conversation is its main thread's)
	EventProject           = "project"      // project settings or state changed
	EventCoordinator       = "coordinator"  // the coordinator started or finished working, or a message would now join its turn ({"busy": bool, "insertable": bool, "queued": [event id], "recovery": input id or ""})
	// EventChannelBindings: an IM binding was added, moved, changed or
	// removed, anywhere; no project_id and no data, the page reads the list.
	EventChannelBindings = "channel_bindings"
	// EventSchedules: a schedule of the project was added, edited, removed,
	// or started or finished a run; no data, the page reads the list.
	EventSchedules = "schedules"
	// EventNextPrompt: a thread's suggested next prompt changed (NextPrompt;
	// an empty text takes it back). Kept only in memory, never in the transcript.
	EventNextPrompt = "next_prompt"
)

// Event is one SSE payload.
type Event struct {
	Type      string `json:"type"`
	ProjectID string `json:"project_id"`
	// Data is the created/changed object (message, thread, thread event,
	// project) or, for message_delta, {"id", "text"}.
	Data any `json:"data"`
	// Threads is, on a thread event, its project's thread counts after the
	// change, so a project list can update its row without re-fetching.
	Threads *db.ThreadCounts `json:"threads,omitempty"`
}

// Hub fans project events out to subscribers (open project pages).
type Hub struct {
	mu sync.Mutex
	// subs are the subscribers of each project; the value says whether one
	// takes transcript entries clipped (SubscribeClipped).
	subs map[string]map[chan []byte]bool
	// clip cuts a transcript entry the way a clipped page read does
	// (ClipEvents); nil sends every entry whole.
	clip func(e db.ThreadEvent) db.ThreadEvent
}

// NewHub builds an empty hub.
func NewHub() *Hub { return &Hub{subs: map[string]map[chan []byte]bool{}} }

// Subscribe returns a channel of encoded events for projectID and a cancel
// func that must be called when the subscriber goes away.
func (h *Hub) Subscribe(projectID string) (<-chan []byte, func()) {
	return h.subscribe(projectID, false)
}

// SubscribeClipped is Subscribe for a page that reads its transcript clipped:
// long tool output and input arrive cut and marked clipped, as on a
// ?clip=true read, and the page reads a call whole when it is opened.
func (h *Hub) SubscribeClipped(projectID string) (<-chan []byte, func()) {
	return h.subscribe(projectID, true)
}

func (h *Hub) subscribe(projectID string, clip bool) (<-chan []byte, func()) {
	ch := make(chan []byte, 256)
	h.mu.Lock()
	if h.subs[projectID] == nil {
		h.subs[projectID] = map[chan []byte]bool{}
	}
	h.subs[projectID][ch] = clip
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[projectID], ch)
		h.mu.Unlock()
	}
}

// Publish sends an event to every subscriber of its project. A subscriber
// that cannot keep up drops events; the page re-fetches on reconnect.
func (h *Hub) Publish(ev Event) {
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	clipped := h.clipped(ev)
	if clipped == nil {
		clipped = b
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	send := func(subs map[chan []byte]bool) {
		for ch, clip := range subs {
			frame := b
			if clip {
				frame = clipped
			}
			select {
			case ch <- frame:
			default:
			}
		}
	}
	send(h.subs[ev.ProjectID])
	if ev.Type != EventMessageDelta && ev.Type != EventNextPrompt && (ev.Type != EventThreadEvent || isDecision(ev.Data)) {
		send(h.subs[AllProjects])
	}
}

// clipped is ev encoded for clipped subscribers, or nil when it would be the
// same: no transcript entry, nothing to cut, or nobody reading clipped.
func (h *Hub) clipped(ev Event) []byte {
	e, ok := ev.Data.(*db.ThreadEvent)
	if !ok || h.clip == nil || ev.Type != EventThreadEvent || !clippable(e) {
		return nil
	}
	h.mu.Lock()
	wanted := false
	for _, clip := range h.subs[ev.ProjectID] {
		wanted = wanted || clip
	}
	h.mu.Unlock()
	if !wanted {
		return nil
	}
	cut := h.clip(*e)
	if !cut.Clipped {
		return nil
	}
	ev.Data = &cut
	b, err := json.Marshal(ev)
	if err != nil {
		return nil
	}
	return b
}

// isDecision reports whether a thread-event frame is a decision card: the one
// transcript entry the all-projects stream forwards. A decision asks the user
// to pick, wherever they are looking; every other entry only matters to the
// page that shows the thread.
func isDecision(data any) bool {
	e, ok := data.(*db.ThreadEvent)
	return ok && e.Kind == db.EvDecision
}
