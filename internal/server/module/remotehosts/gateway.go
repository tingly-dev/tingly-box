package remotehosts

// The Projects gateway (.design/remote-hosts.md D14): one Projects API for
// every machine. It sits in front of Projects' own routes, after user auth.
// An id `<host>~<id>` in the path, or `?host=` on a route that names no
// entity, sends the request to that host's tingly-box through its SSH tunnel,
// with the prefix taken off on the way there and put on every entity id of
// the answer. The project and recent-thread lists and the all-projects event
// stream are this box's merged with each host's chosen projects. Anything
// else goes on to this box's Projects unchanged.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Origin is where a merged list's entry comes from; absent for this box's.
type Origin struct {
	HostID   string `json:"host_id"`
	HostName string `json:"host_name"`
	State    string `json:"state"`
}

// Gateway is the middleware Projects' routes run after user auth. group is
// the route group it is installed on: a route's declared class
// (swagger.WithRemoteClass) is read from it.
func (h *Handler) Gateway(group *swagger.RouteGroup) gin.HandlerFunc {
	api := h.projectsAPI(group)
	return func(c *gin.Context) { h.projectsGateway(c, api) }
}

func (h *Handler) projectsGateway(c *gin.Context, api *gatewayAPI) {
	if !h.projectsOn() || h.mgr == nil {
		c.Next()
		return
	}
	if h.dispatch(c, api) {
		return
	}
	r := c.Request
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/api/v1/projects":
			if r.URL.Query().Get("archived") != "true" {
				h.mergeList(c, "projects")
				return
			}
		case "/api/v1/projects/bookmarks":
			if !r.URL.Query().Has("project") && !r.URL.Query().Has("thread") && c.Query("local") != "true" {
				h.mergeList(c, "bookmarks")
				return
			}
		case threadsPrefix:
			h.mergeList(c, "threads")
			return
		case "/api/v1/projects/events":
			if c.Query("local") != "true" {
				c.Set(projects.RemoteEventsKey, projects.RemoteEvents(h.relayEvents))
			}
		}
	}
	c.Next()
}

// target is the host a request is for and its path on that host: from the
// `<host>~` ids in the path, or `?host=` on a route without one. "" is this
// box. Ids of two hosts in one path, or a path id and a different `?host=`,
// are refused.
func target(r *http.Request) (host, remotePath string, err error) {
	segs := strings.Split(r.URL.Path, "/")
	for i, seg := range segs {
		h, id, ok := remotehost.SplitID(seg)
		if !ok {
			continue
		}
		if host != "" && h != host {
			return "", "", errors.New("one request addresses one machine")
		}
		host, segs[i] = h, id
	}
	if q := r.URL.Query().Get("host"); q != "" {
		if !remotehost.ValidHostID(q) || (host != "" && q != host) {
			return "", "", errors.New("host does not match the ids")
		}
		host = q
	}
	return host, strings.Join(segs, "/"), nil
}

func (h *Handler) forward(c *gin.Context, host, remotePath string, class routeClass, api *gatewayAPI) {
	r := c.Request
	q := r.URL.Query()
	q.Del("host")
	background := q.Get("_background") == "1"
	q.Del("_background")
	for k, vs := range q {
		for i, v := range vs {
			vs[i] = remotehost.StripHost(host, v)
		}
		q[k] = vs
	}
	var body io.Reader
	length := r.ContentLength
	if r.Body != nil && r.Method != http.MethodGet {
		limited := http.MaxBytesReader(c.Writer, r.Body, remotehost.MaxProxyBody)
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			raw, err := io.ReadAll(limited)
			if err != nil {
				h.fail(c, remotehost.ErrBodyTooLarge)
				return
			}
			if api.keepBody == nil || !api.keepBody(c.FullPath()) {
				raw = remotehost.StripJSON(host, raw)
			}
			if api.checkBody != nil && !api.checkBody(c, host, raw) {
				return
			}
			body, length = bytes.NewReader(raw), int64(len(raw))
		} else {
			// Uploads stream through untouched.
			body = limited
		}
	}
	// Passive reads (the sidebar and polls) must not wake or pin a host.
	passive := background
	if r.Method != http.MethodGet || !passive {
		release, err := h.mgr.Access(r.Context(), host)
		if err != nil {
			h.fail(c, err)
			return
		}
		defer release()
	}
	if api.remotePath != nil {
		remotePath = api.remotePath(r.Context(), host, remotePath)
	}
	resp, err := h.mgr.RoundTrip(r.Context(), host, r.Method, remotePath, q.Encode(), r.Header, body, length)
	if err != nil {
		h.fail(c, err)
		return
	}
	defer resp.Body.Close()
	if api.refuse != nil && api.refuse(c, resp) {
		return
	}
	ctype := resp.Header.Get("Content-Type")
	switch {
	case class == routePlain:
		_ = remotehost.CopyResponse(c.Writer, resp)
	case strings.HasPrefix(ctype, "application/json"):
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			h.fail(c, err)
			return
		}
		if api.created != nil && resp.StatusCode/100 == 2 {
			api.created(c, host, raw)
		}
		raw = api.prefix(c, host, raw)
		for _, name := range []string{"Content-Type", "Cache-Control"} {
			if v := resp.Header.Get(name); v != "" {
				c.Writer.Header().Set(name, v)
			}
		}
		c.Writer.WriteHeader(resp.StatusCode)
		_, _ = c.Writer.Write(raw)
	default:
		_ = remotehost.CopyResponse(c.Writer, resp)
	}
}

// chooseCreated adds a project created on host through the gateway (a new
// project, a newly opened folder) to the host's chosen projects (D12), so it
// is in the merged list the page goes to next. Already chosen: nothing.
func (h *Handler) chooseCreated(host string, raw []byte) {
	var p struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Type string `json:"type"`
		Path string `json:"path"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ID == "" {
		return
	}
	st, err := h.mgr.Status(host)
	if err != nil {
		return
	}
	for _, ref := range st.Projects {
		if ref.ID == p.ID {
			return
		}
	}
	refs := append(append([]remotehost.ProjectRef(nil), st.Projects...), remotehost.ProjectRef{ID: p.ID, Name: p.Name, Type: p.Type, Path: p.Path})
	if _, err := h.mgr.SetProjects(host, refs); err == nil {
		_ = h.persist()
	}
}

// chosen is a host's subscription list (D12) by the host's own ids.
func chosen(st remotehost.RemoteHostStatus) map[string]remotehost.ProjectRef {
	out := make(map[string]remotehost.ProjectRef, len(st.Projects))
	for _, p := range st.Projects {
		out[p.ID] = p
	}
	return out
}

// mergeList answers the project list (or recent threads) as this box's plus
// each host's chosen projects (their threads), ids prefixed, each with its
// origin. A host that is not connected still lists its chosen projects, as
// rows with no counts, so they stay in place with the host's state.
func (h *Handler) mergeList(c *gin.Context, key string) {
	// This box's answer, whole: never a 304, the merged body is not its.
	c.Request.Header.Del("If-None-Match")
	rec := &bufferWriter{ResponseWriter: c.Writer, header: http.Header{}, status: http.StatusOK}
	c.Writer = rec
	c.Next()
	c.Writer = rec.ResponseWriter
	if rec.status != http.StatusOK {
		rec.replay()
		return
	}
	var local map[string]json.RawMessage
	var items []json.RawMessage
	if json.Unmarshal(rec.body.Bytes(), &local) != nil || json.Unmarshal(local[key], &items) != nil {
		rec.replay()
		return
	}

	hosts := h.mgr.List()
	extra := make([][]json.RawMessage, len(hosts))
	missing := make([]bool, len(hosts))
	var wg sync.WaitGroup
	for i, st := range hosts {
		refs := chosen(st)
		if len(refs) == 0 {
			continue
		}
		wg.Add(1)
		go func(i int, st remotehost.RemoteHostStatus) {
			defer wg.Done()
			extra[i], missing[i] = h.remoteItems(c.Request.Context(), st, refs, key, c.Request.URL.RawQuery)
		}(i, st)
	}
	wg.Wait()
	for i, e := range extra {
		if key == "bookmarks" && missing[i] {
			local["partial"] = json.RawMessage(`true`)
		}
		items = append(items, e...)
	}
	merged, _ := json.Marshal(items)
	local[key] = merged
	out, _ := json.Marshal(local)
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write(out)
}

func (h *Handler) remoteItems(ctx context.Context, st remotehost.RemoteHostStatus, refs map[string]remotehost.ProjectRef, key, rawQuery string) ([]json.RawMessage, bool) {
	origin := Origin{HostID: st.ID, HostName: st.Name, State: string(st.State)}
	var items []map[string]any
	if st.State == remotehost.StateOnline {
		rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		path := "/api/v1/projects"
		if key == "bookmarks" {
			path += "/bookmarks"
		} else if key == "threads" {
			path = h.remotePath(rctx, st.ID, threadsPrefix)
		}
		resp, err := h.mgr.RoundTrip(rctx, st.ID, http.MethodGet, path, rawQuery, http.Header{"Accept": {"application/json"}}, nil, 0)
		if err == nil {
			defer resp.Body.Close()
			var body map[string]json.RawMessage
			if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&body) == nil {
				if json.Unmarshal(body[key], &items) != nil {
					items = nil
				}
			}
		}
	}
	seen := map[string]bool{}
	var out []json.RawMessage
	for _, it := range items {
		pid, _ := it["project_id"].(string)
		if key == "projects" {
			pid, _ = it["id"].(string)
		}
		if _, ok := refs[pid]; !ok {
			continue
		}
		seen[pid] = true
		raw, _ := json.Marshal(it)
		var prefixed map[string]any
		_ = json.Unmarshal(remotehost.PrefixIDs(st.ID, raw), &prefixed)
		prefixed["origin"] = origin
		b, _ := json.Marshal(prefixed)
		out = append(out, b)
	}
	if key == "projects" {
		// Chosen but not listed (the host offline, or the project gone):
		// a row with no counts, in place, marked by its origin's state.
		for id, ref := range refs {
			if seen[id] {
				continue
			}
			stub := map[string]any{
				"id": remotehost.RemoteID(st.ID, id), "name": ref.Name, "type": ref.Type, "path": ref.Path,
				"starred": false, "paused": false, "repos": []any{},
				"threads": map[string]int{"working": 0, "waiting": 0, "failed": 0, "ready": 0, "idle": 0, "resolved": 0},
				"origin":  Origin{HostID: st.ID, HostName: st.Name, State: string(st.State)},
				"missing": st.State == remotehost.StateOnline,
			}
			b, _ := json.Marshal(stub)
			out = append(out, b)
		}
	}
	return out, items == nil
}

// The workspace follows chosen projects on each online machine. A detail
// subscription has its own lifetime so a host going offline only detaches it.
func (h *Handler) relayEvents(ctx context.Context, project string, ready func(), emit func([]byte) bool) {
	if project != "" {
		if host, id, ok := remotehost.SplitID(project); ok {
			h.follow(ctx, host, id, ready, emit)
		}
		return
	}
	for _, st := range h.mgr.List() {
		if len(st.Projects) == 0 {
			continue
		}
		go func() {
			for ctx.Err() == nil {
				h.follow(ctx, st.ID, "", ready, emit)
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
		}()
	}
}

func (h *Handler) follow(ctx context.Context, host, project string, ready func(), emit func([]byte) bool) {
	st, err := h.mgr.Status(host)
	if err != nil || st.State != remotehost.StateOnline {
		return
	}
	refs := chosen(st)
	conn, err := h.mgr.DialProjectEvents(ctx, host)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 20)
	if wsjson.Write(ctx, conn, projects.EventWatch{Project: project, Watch: true}) != nil {
		return
	}
	for {
		var frame projects.EventFrame
		if wsjson.Read(ctx, conn, &frame) != nil || frame.State == "detached" {
			return
		}
		if frame.Project != project {
			continue
		}
		if frame.State == "ready" {
			ready()
			continue
		}
		var ev struct {
			ProjectID string `json:"project_id"`
		}
		if json.Unmarshal(frame.Event, &ev) != nil {
			continue
		}
		if project == "" {
			if _, ok := refs[ev.ProjectID]; !ok {
				continue
			}
		} else if ev.ProjectID != project {
			continue
		}
		if !emit(remotehost.PrefixIDs(host, frame.Event)) {
			return
		}
	}
}

// bufferWriter holds a handler's answer so the gateway can add to it.
type bufferWriter struct {
	gin.ResponseWriter
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *bufferWriter) Header() http.Header         { return w.header }
func (w *bufferWriter) WriteHeader(code int)        { w.status = code }
func (w *bufferWriter) WriteHeaderNow()             {}
func (w *bufferWriter) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *bufferWriter) WriteString(s string) (int, error) {
	return w.body.WriteString(s)
}
func (w *bufferWriter) Status() int   { return w.status }
func (w *bufferWriter) Written() bool { return w.body.Len() > 0 }
func (w *bufferWriter) Size() int     { return w.body.Len() }
func (w *bufferWriter) Flush()        {}

func (w *bufferWriter) replay() {
	for k, vs := range w.header {
		w.ResponseWriter.Header()[k] = vs
	}
	w.ResponseWriter.WriteHeader(w.status)
	_, _ = w.ResponseWriter.Write(w.body.Bytes())
}
