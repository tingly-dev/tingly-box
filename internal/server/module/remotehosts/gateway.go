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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
)

// Origin is where a merged list's entry comes from; absent for this box's.
type Origin struct {
	HostID   string `json:"host_id"`
	HostName string `json:"host_name"`
	State    string `json:"state"`
}

// routePattern turns gin's matched route (`/threads/:id`) into the route
// table's form (`/threads/{id}`).
func routePattern(full string) string {
	return paramSeg.ReplaceAllString(full, "{$1}")
}

var paramSeg = regexp.MustCompile(`:([A-Za-z0-9_]+)`)

// Gateway is the middleware Projects' routes run after user auth.
func (h *Handler) Gateway(c *gin.Context) {
	if h.enabled == nil || !h.enabled() || h.mgr == nil {
		c.Next()
		return
	}
	h.mgr.StartEnabled()
	host, remotePath, err := target(c.Request)
	if err != nil {
		apierr.Message(c, http.StatusBadRequest, err.Error())
		c.Abort()
		return
	}
	if host != "" {
		// Only Projects' own routes reach here (the gateway sits on their
		// group); each must be classified, and only forwardable ones go out.
		class := projectsRoutes[c.Request.Method+" "+routePattern(c.FullPath())]
		if class != routeRewrite && class != routePlain {
			apierr.Message(c, http.StatusForbidden, "this route is not open to remote hosts")
			c.Abort()
			return
		}
		st, err := h.mgr.Status(host)
		if err != nil {
			apierr.Message(c, http.StatusNotFound, "remote host not found")
			c.Abort()
			return
		}
		// A host heading is a filtered index, never a passthrough. Do not
		// forward arbitrary query parameters (thread would include side text).
		q := c.Request.URL.Query()
		if remotePath == "/api/v1/projects/bookmarks" && c.Request.Method == http.MethodGet && !q.Has("project") && !q.Has("thread") {
			refs := chosen(st)
			rows := make([]json.RawMessage, 0)
			partial := false
			if len(refs) != 0 {
				items, missing := h.remoteItems(c.Request.Context(), st, refs, "bookmarks", "")
				rows = append(rows, items...)
				partial = missing
			}
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusOK, gin.H{"bookmarks": rows, "partial": partial})
			return
		}
		// Unlike projects and threads, a scoped bookmark read also returns
		// saved side messages. Never forward a host-wide query. The source
		// verifies the thread belongs to this project on reads and writes.
		if strings.Contains(c.FullPath(), "/bookmarks") {
			ids := c.Request.URL.Query()["project"]
			_, allowed := chosen(st)[remotehost.StripHost(host, c.Query("project"))]
			if len(ids) != 1 || !allowed {
				apierr.Message(c, http.StatusForbidden, "project unavailable")
				c.Abort()
				return
			}
		}
		h.forward(c, host, remotePath, class)
		c.Abort()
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
			h.mergeEvents(c)
			return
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

func (h *Handler) forward(c *gin.Context, host, remotePath string, class routeClass) {
	r := c.Request
	q := r.URL.Query()
	q.Del("host")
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
			// Side messages and their receipts are literal strings, not entity IDs.
			if !strings.Contains(c.FullPath(), "/bookmarks") && !strings.HasSuffix(c.FullPath(), "/btw") {
				raw = remotehost.StripJSON(host, raw)
			}
			body, length = bytes.NewReader(raw), int64(len(raw))
		} else {
			// Uploads stream through untouched.
			body = limited
		}
	}
	resp, err := h.mgr.RoundTrip(r.Context(), host, r.Method, h.remotePath(r.Context(), host, remotePath), q.Encode(), r.Header, body, length)
	if err != nil {
		h.fail(c, err)
		return
	}
	defer resp.Body.Close()
	ctype := resp.Header.Get("Content-Type")
	switch {
	case class == routePlain:
		_ = remotehost.CopyResponse(c.Writer, resp)
	case strings.HasPrefix(ctype, "text/event-stream"):
		copyEvents(c.Writer, resp, host, nil)
	case strings.HasPrefix(ctype, "application/json"):
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			h.fail(c, err)
			return
		}
		if r.Method == http.MethodPost && c.FullPath() == "/api/v1/projects" && resp.StatusCode/100 == 2 {
			h.chooseCreated(host, raw)
		}
		raw = remotehost.PrefixIDs(host, raw)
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

// copyEvents relays an event stream, prefixing each frame's ids. keep, when
// set, drops frames about a project it does not hold (the remote's own id).
func copyEvents(w gin.ResponseWriter, resp *http.Response, host string, keep func(projectID string) bool) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	readEvents(resp.Body, host, keep, func(frame []byte) bool {
		if _, err := w.Write(frame); err != nil {
			return false
		}
		w.Flush()
		return true
	})
}

// readEvents reads SSE frames from body and hands each one, ids prefixed, to
// emit; it stops when emit returns false or the body ends.
func readEvents(body io.Reader, host string, keep func(string) bool, emit func([]byte) bool) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	var frame bytes.Buffer
	drop := false
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			if frame.Len() > 0 && !drop {
				frame.WriteString("\n")
				if !emit(frame.Bytes()) {
					return
				}
			}
			frame.Reset()
			drop = false
			continue
		}
		if data, ok := bytes.CutPrefix(line, []byte("data: ")); ok {
			if keep != nil {
				var ev struct {
					ProjectID string `json:"project_id"`
				}
				if json.Unmarshal(data, &ev) == nil && !keep(ev.ProjectID) {
					drop = true
				}
			}
			frame.WriteString("data: ")
			frame.Write(remotehost.PrefixIDs(host, data))
			frame.WriteString("\n")
			continue
		}
		frame.Write(line)
		frame.WriteString("\n")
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

// mergeEvents is the all-projects stream: this box's, with each connected
// host's events about its chosen projects mixed in (ids prefixed). The
// browser keeps one connection for every machine.
func (h *Handler) mergeEvents(c *gin.Context) {
	fw := &frameWriter{ResponseWriter: c.Writer}
	c.Writer = fw
	ctx, cancel := context.WithCancel(c.Request.Context())
	var wg sync.WaitGroup
	for _, st := range h.mgr.List() {
		if len(st.Projects) == 0 {
			continue
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			h.relayHost(ctx, id, fw)
		}(st.ID)
	}
	c.Next()
	// No host frame may reach the response once the handler is done with it.
	fw.close()
	cancel()
	wg.Wait()
	c.Writer = fw.ResponseWriter
}

// relayHost follows one host's all-projects stream for as long as ctx lives,
// reopening it whenever the host is (back) online.
func (h *Handler) relayHost(ctx context.Context, id string, fw *frameWriter) {
	for ctx.Err() == nil {
		st, err := h.mgr.Status(id)
		if err != nil {
			return
		}
		if st.State == remotehost.StateOnline {
			refs := chosen(st)
			resp, err := h.mgr.RoundTrip(ctx, id, http.MethodGet, "/api/v1/projects/events", "", http.Header{"Accept": {"text/event-stream"}}, nil, 0)
			if err == nil {
				if resp.StatusCode == http.StatusOK {
					readEvents(resp.Body, id, func(pid string) bool { _, ok := refs[pid]; return ok }, fw.writeFrame)
				}
				resp.Body.Close()
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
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

// frameWriter lets this box's stream and the hosts' share one response: the
// local handler's writes go out a whole frame at a time, and a host's frame
// waits until the local handler has sent its headers.
type frameWriter struct {
	gin.ResponseWriter
	mu      sync.Mutex
	pending bytes.Buffer
	started bool
	closed  bool
	queued  [][]byte
}

func (w *frameWriter) close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
}

func (w *frameWriter) WriteHeader(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ResponseWriter.WriteHeader(code)
	w.start()
}

func (w *frameWriter) start() {
	if w.started {
		return
	}
	w.started = true
	w.ResponseWriter.WriteHeaderNow()
	for _, f := range w.queued {
		_, _ = w.ResponseWriter.Write(f)
	}
	w.queued = nil
	w.ResponseWriter.Flush()
}

func (w *frameWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.start()
	w.pending.Write(b)
	for {
		i := bytes.Index(w.pending.Bytes(), []byte("\n\n"))
		if i < 0 {
			break
		}
		frame := w.pending.Next(i + 2)
		if _, err := w.ResponseWriter.Write(frame); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func (w *frameWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func (w *frameWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started {
		w.ResponseWriter.Flush()
	}
}

// writeFrame adds one host frame; false once the client is gone.
func (w *frameWriter) writeFrame(frame []byte) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	if !w.started {
		if len(w.queued) < 256 {
			w.queued = append(w.queued, append([]byte(nil), frame...))
		}
		return true
	}
	if _, err := w.ResponseWriter.Write(frame); err != nil {
		return false
	}
	w.ResponseWriter.Flush()
	return true
}
