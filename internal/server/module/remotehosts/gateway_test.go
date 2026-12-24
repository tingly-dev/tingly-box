package remotehosts

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
)

// fakeRemote stands in for a remote tingly-box's Projects API, with answers
// shaped like the real ones (ids, nested threads, an event payload).
type fakeRemote struct {
	mu   sync.Mutex
	seen []string // "METHOD path?query body"
	// legacy serves threads at /api/v1/threads…, as a tingly-box from
	// before the one Projects prefix did.
	legacy bool
}

func (f *fakeRemote) record(r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
	f.mu.Unlock()
}

func (f *fakeRemote) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.seen) == 0 {
		return ""
	}
	return f.seen[len(f.seen)-1]
}

func (f *fakeRemote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	if r.Header.Get("Authorization") != "Bearer remote-token" {
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	}
	j := func(s string) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, s)
	}
	threads := "/api/v1/projects/threads"
	if f.legacy {
		threads = "/api/v1/threads"
	}
	switch {
	case r.URL.Path == "/api/v1/projects/bookmarks":
		if r.URL.Query().Get("project") == "p1" {
			j(`{"bookmarks":[{"id":"a","thread_id":"t1","project_id":"p1"}]}`)
			return
		}
		j(`{"bookmarks":[{"id":"a","thread_id":"t1","project_id":"p1"},{"id":"b","project_id":"p2","excerpt":"hidden"}]}`)
	case r.URL.Path == threads+"/permission-modes":
		j(`{"modes":["default"]}`)
	case r.URL.Path == "/api/v1/projects" && r.Method == http.MethodPost:
		j(`{"id":"p7","name":"new-one","type":"project","main_thread_id":"m7"}`)
	case r.URL.Path == "/api/v1/projects":
		j(`{"projects":[{"id":"p1","name":"api","type":"project","main_thread_id":"m1","threads":{"waiting":1}},{"id":"p2","name":"other","type":"project"}]}`)
	case r.URL.Path == threads:
		j(`{"threads":[{"id":"t1","project_id":"p1","session_id":"s-1"},{"id":"t9","project_id":"p2"}]}`)
	case r.URL.Path == "/api/v1/projects/p1":
		j(`{"project":{"id":"p1","main_thread_id":"m1"},"threads":[{"id":"t1","project_id":"p1","parent_id":"m1","session_id":"s-1"}]}`)
	case r.URL.Path == threads+"/t1/events":
		j(`{"events":[{"id":"e1","thread_id":"t1","kind":"decision","request_id":"r1","source":"thread","source_ref":"t2","payload":"{\"thread_id\":\"t1\",\"options\":[\"a~b\"]}"},{"id":"e2","thread_id":"t1","source":"im","source_ref":"chat-7","source_chat_id":"c9"}]}`)
	case r.URL.Path == threads+"/t1/messages":
		j(`{"ok":true}`)
	case r.URL.Path == "/api/v1/projects/models":
		j(`{"models":[{"id":"sonnet"}]}`)
	case r.URL.Path == "/api/v1/projects/profiles":
		j(`{"profiles":[{"id":"p1","name":"remote work"}]}`)
	case r.URL.Path == "/api/v1/projects/profiles/models":
		j(`{"unified":false,"tiers":[{"alias":"","model":"glm"}]}`)
	case r.URL.Path == "/api/v1/projects/p1/events":
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"project_id\":\"p2\"}\n\ndata: {\"project_id\":\"p1\",\"data\":{\"thread_id\":\"t1\"}}\n\n")
	case r.URL.Path == "/api/v1/projects/events":
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"type\":\"thread\",\"project_id\":\"p2\",\"data\":{\"id\":\"t9\"}}\n\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"thread\",\"project_id\":\"p1\",\"data\":{\"id\":\"t1\",\"project_id\":\"p1\"}}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	default:
		http.NotFound(w, r)
	}
}

// gatewayEnv is this box's Projects (a few stub routes) behind the gateway,
// with host "dev" online over the fake remote and project p1 chosen.
func gatewayEnv(t *testing.T) (*httptest.Server, *fakeRemote, *remotehost.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	fake := &fakeRemote{}
	remote := httptest.NewServer(fake)
	t.Cleanup(remote.Close)

	mgr, err := remotehost.NewManager(context.Background(), nil, filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	u, _ := url.Parse(remote.URL)
	if _, err := mgr.Add(remotehost.HostConfig{
		ID: "dev", Name: "dev-box", Enabled: false,
		SSH:      remotehost.SSHAuth{Host: "127.0.0.1", Port: 22, User: "u", Auth: remotehost.AuthAgent},
		Remote:   remotehost.Endpoint{Scheme: "http", Endpoint: u.Host},
		Projects: []remotehost.ProjectRef{{ID: "p1", Name: "api", Type: "project"}},
	}, remotehost.Secret{Token: "remote-token"}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.AttachForTesting("dev", remote.Client()); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Add(remotehost.HostConfig{
		ID: "off", Name: "off-box", Enabled: true,
		SSH:      remotehost.SSHAuth{Host: "127.0.0.1", Port: 1, User: "u", Auth: remotehost.AuthPassword},
		Projects: []remotehost.ProjectRef{{ID: "q1", Name: "parked", Type: "folder", Path: "/srv/q"}},
	}, remotehost.Secret{Token: "x", Password: "p"}); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(nil, mgr, func() bool { return true })
	r := gin.New()
	g := r.Group("/api/v1", h.Gateway)
	g.POST("/projects", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) })
	g.GET("/projects", func(c *gin.Context) { c.JSON(200, gin.H{"projects": []gin.H{{"id": "L1"}}}) })
	g.GET("/projects/threads", func(c *gin.Context) { c.JSON(200, gin.H{"threads": []gin.H{{"id": "LT", "project_id": "L1"}}}) })
	g.GET("/projects/bookmarks", func(c *gin.Context) { c.JSON(200, gin.H{"bookmarks": []gin.H{{"id": "a"}}}) })
	g.PUT("/projects/threads/:id/bookmarks/:target", func(c *gin.Context) { c.Status(200) })
	g.GET("/projects/:id", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("id")}) })
	g.GET("/projects/:id/events", func(c *gin.Context) {})
	g.GET("/projects/models", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) })
	g.GET("/projects/profiles", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) })
	g.GET("/projects/profiles/models", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) })
	g.GET("/projects/channel-bindings", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) })
	g.GET("/projects/threads/:id/events", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("id")}) })
	g.POST("/projects/threads/:id/messages", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("id")}) })
	g.GET("/projects/events", func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Status(200)
		_, _ = io.WriteString(c.Writer, "data: {\"type\":\"thread\",\"project_id\":\"L1\"}\n\n")
		c.Writer.Flush()
		<-c.Request.Context().Done()
	})
	local := httptest.NewServer(r)
	t.Cleanup(local.Close)
	return local, fake, mgr
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestGatewayDispatchesByID(t *testing.T) {
	local, fake, _ := gatewayEnv(t)

	// A remote project: its ids come back as the UI's, the session id as is.
	code, body := getJSON(t, local.URL+"/api/v1/projects/dev~p1")
	if code != 200 {
		t.Fatalf("status %d %v", code, body)
	}
	if got := fake.last(); !strings.HasPrefix(got, "GET /api/v1/projects/p1 ") {
		t.Fatalf("remote saw %q", got)
	}
	th := body["threads"].([]any)[0].(map[string]any)
	if body["project"].(map[string]any)["id"] != "dev~p1" || th["id"] != "dev~t1" || th["parent_id"] != "dev~m1" || th["project_id"] != "dev~p1" || th["session_id"] != "s-1" {
		t.Fatalf("ids not rewritten as the contract says: %v", body)
	}

	// This box's ids stay this box's.
	if _, body := getJSON(t, local.URL+"/api/v1/projects/L1"); body["local"] != "L1" {
		t.Fatalf("local project went elsewhere: %v", body)
	}
}

func TestGatewayRoundTripsIDs(t *testing.T) {
	local, fake, _ := gatewayEnv(t)

	// Query values the page got from the gateway go back as the remote's own.
	_, body := getJSON(t, local.URL+"/api/v1/projects/threads/dev~t1/events?before=dev~e1&limit=5")
	if got := fake.last(); !strings.Contains(got, "before=e1") || strings.Contains(got, "dev~") {
		t.Fatalf("remote saw %q", got)
	}
	evs := body["events"].([]any)
	e1, e2 := evs[0].(map[string]any), evs[1].(map[string]any)
	if e1["id"] != "dev~e1" || e1["thread_id"] != "dev~t1" || e1["source_ref"] != "dev~t2" || e1["request_id"] != "r1" {
		t.Fatalf("event ids: %v", e1)
	}
	if !strings.Contains(e1["payload"].(string), `"thread_id":"dev~t1"`) || !strings.Contains(e1["payload"].(string), `"a~b"`) {
		t.Fatalf("payload ids: %v", e1["payload"])
	}
	if e2["source_ref"] != "chat-7" || e2["source_chat_id"] != "c9" {
		t.Fatalf("an IM source is not a thread: %v", e2)
	}

	// A write: path and JSON ids stripped, free text untouched.
	resp, err := http.Post(local.URL+"/api/v1/projects/threads/dev~t1/messages", "application/json",
		strings.NewReader(`{"content":"see ~/src and a~b","attachments":["dev~x1"]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	got := fake.last()
	if !strings.HasPrefix(got, "POST /api/v1/projects/threads/t1/messages ") || !strings.Contains(got, `"see ~/src and a~b"`) || !strings.Contains(got, `["x1"]`) {
		t.Fatalf("remote saw %q", got)
	}
}

func TestGatewayHostParamAndPlainRoutes(t *testing.T) {
	local, fake, _ := gatewayEnv(t)
	_, body := getJSON(t, local.URL+"/api/v1/projects/models?host=dev")
	if got := fake.last(); !strings.HasPrefix(got, "GET /api/v1/projects/models ") {
		t.Fatalf("remote saw %q", got)
	}
	if m := body["models"].([]any)[0].(map[string]any); m["id"] != "sonnet" {
		t.Fatalf("a model id is not an entity: %v", m)
	}
	if _, body := getJSON(t, local.URL+"/api/v1/projects/models"); body["local"] != true {
		t.Fatalf("no host: this box's models, got %v", body)
	}
}

// TestGatewayProfileAPI: a remote project's launch picker reads that
// host's profiles and tiers through Projects' profile API (D15); profile ids
// are that machine's names, not entities, and pass unprefixed.
func TestGatewayProfileAPI(t *testing.T) {
	local, fake, _ := gatewayEnv(t)
	_, body := getJSON(t, local.URL+"/api/v1/projects/profiles?host=dev")
	if got := fake.last(); !strings.HasPrefix(got, "GET /api/v1/projects/profiles ") {
		t.Fatalf("remote saw %q", got)
	}
	if p := body["profiles"].([]any)[0].(map[string]any); p["id"] != "p1" || p["name"] != "remote work" {
		t.Fatalf("a profile id is not an entity: %v", p)
	}
	getJSON(t, local.URL+"/api/v1/projects/profiles/models?profile=p1&host=dev")
	if got := fake.last(); !strings.HasPrefix(got, "GET /api/v1/projects/profiles/models?profile=p1 ") {
		t.Fatalf("remote saw %q", got)
	}
	if _, body := getJSON(t, local.URL+"/api/v1/projects/profiles"); body["local"] != true {
		t.Fatalf("no host: this box's profiles, got %v", body)
	}
}

func TestGatewayRefuses(t *testing.T) {
	local, _, _ := gatewayEnv(t)
	for path, want := range map[string]int{
		"/api/v1/projects/nope~p1":                        http.StatusNotFound,           // unknown host
		"/api/v1/projects/off~q1":                         http.StatusServiceUnavailable, // not connected
		"/api/v1/projects/threads/dev~t1/events?host=off": http.StatusBadRequest,         // two machines
		"/api/v1/projects/channel-bindings?host=dev":      http.StatusForbidden,          // this box's IM only
		"/api/v1/projects/models?host=a/b":                http.StatusBadRequest,
	} {
		if code, body := getJSON(t, local.URL+path); code != want {
			t.Errorf("%s: %d %v, want %d", path, code, body, want)
		}
	}
}

func TestGatewayMergesLists(t *testing.T) {
	local, _, _ := gatewayEnv(t)
	_, body := getJSON(t, local.URL+"/api/v1/projects")
	byID := map[string]map[string]any{}
	for _, p := range body["projects"].([]any) {
		m := p.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if _, ok := byID["L1"]; !ok {
		t.Fatalf("this box's project missing: %v", body)
	}
	p1 := byID["dev~p1"]
	if p1 == nil || p1["main_thread_id"] != "dev~m1" || p1["origin"].(map[string]any)["host_id"] != "dev" {
		t.Fatalf("chosen remote project: %v", body)
	}
	if _, ok := byID["dev~p2"]; ok {
		t.Fatal("a project not chosen must not be listed")
	}
	q1 := byID["off~q1"]
	if q1 == nil || q1["path"] != "/srv/q" || q1["origin"].(map[string]any)["state"] == "online" {
		t.Fatalf("an offline host's chosen folder stays listed with its state: %v", q1)
	}

	_, body = getJSON(t, local.URL+"/api/v1/projects/threads")
	var ids []string
	for _, th := range body["threads"].([]any) {
		ids = append(ids, th.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "LT,dev~t1" {
		t.Fatalf("recent threads: %v", ids)
	}
}

func TestGatewayMergesEventStreams(t *testing.T) {
	local, _, _ := gatewayEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, local.URL+"/api/v1/projects/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	var got []string
	for sc.Scan() && len(got) < 2 {
		if line := sc.Text(); strings.HasPrefix(line, "data: ") {
			got = append(got, line)
		}
	}
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, `"project_id":"L1"`) || !strings.Contains(joined, `"project_id":"dev~p1"`) {
		t.Fatalf("merged stream: %v", got)
	}
	if strings.Contains(joined, "p2") {
		t.Fatalf("an unchosen project's event leaked: %v", got)
	}
}

func TestGatewayReachesALegacyHostsThreads(t *testing.T) {
	local, fake, _ := gatewayEnv(t)
	fake.legacy = true

	_, body := getJSON(t, local.URL+"/api/v1/projects/threads/dev~t1/events")
	if got := fake.last(); !strings.HasPrefix(got, "GET /api/v1/threads/t1/events ") {
		t.Fatalf("remote saw %q", got)
	}
	if evs, _ := body["events"].([]any); len(evs) != 2 {
		t.Fatalf("events: %v", body)
	}

	_, body = getJSON(t, local.URL+"/api/v1/projects/threads")
	var ids []string
	for _, th := range body["threads"].([]any) {
		ids = append(ids, th.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "LT,dev~t1" {
		t.Fatalf("recent threads from an old host: %v", ids)
	}
}

func TestGatewayChoosesAProjectItCreates(t *testing.T) {
	local, fake, mgr := gatewayEnv(t)
	resp, err := http.Post(local.URL+"/api/v1/projects?host=dev", "application/json", strings.NewReader(`{"name":"new-one"}`))
	if err != nil {
		t.Fatal(err)
	}
	var created map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if got := fake.last(); !strings.HasPrefix(got, "POST /api/v1/projects ") {
		t.Fatalf("remote saw %q", got)
	}
	if created["id"] != "dev~p7" {
		t.Fatalf("created: %v", created)
	}
	// It is chosen, so the merged list the page goes to next has it.
	st, _ := mgr.Status("dev")
	if len(st.Projects) != 2 || st.Projects[1].ID != "p7" || st.Projects[1].Name != "new-one" {
		t.Fatalf("chosen: %+v", st.Projects)
	}
}

func TestBookmarkScope(t *testing.T) {
	local, _, _ := gatewayEnv(t)
	base := local.URL + "/api/v1/projects/bookmarks"
	for q, n := range map[string]int{"": 2, "?project=L1": 1, "?host=dev&project=dev~p1&thread=dev~t1": 1} {
		code, b := getJSON(t, base+q)
		data, _ := json.Marshal(b)
		rows, _ := b["bookmarks"].([]any)
		if code != 200 || (q == "" && b["partial"] != true) || len(rows) != n || strings.Contains(string(data), "hidden") || (q != "?project=L1" && !strings.Contains(string(data), "dev~a")) {
			t.Errorf("%s: %d %s", q, code, data)
		}
	}
	code, localList := getJSON(t, base+"?local=true")
	rows, ok := localList["bookmarks"].([]any)
	if code != 200 || !ok || len(rows) != 1 || rows[0].(map[string]any)["id"] != "a" {
		t.Errorf("local only: %d %v", code, localList)
	}
	for _, q := range []string{"?host=dev", "?host=off", "?host=dev&thread=dev~t1", "?host=dev&project=dev~p2", "?host=dev&project=dev~p1&project=p2"} {
		if code, _ := getJSON(t, base+q); code != 403 {
			t.Errorf("%s got %d", q, code)
		}
	}
	req, _ := http.NewRequest("PUT", local.URL+"/api/v1/projects/threads/dev~t1/bookmarks/dev~a?project=dev~p2", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal(res.Status)
	}
}

func TestPassiveReadsLeaveDisconnectedHostIdle(t *testing.T) {
	local, _, mgr := gatewayEnv(t)
	h := NewHandler(nil, mgr, func() bool { return true })
	r := gin.New()
	r.GET("/remote-hosts", h.gate, h.list)
	if _, err := mgr.Disconnect("off"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/remote-hosts", nil))
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Code)
		}
		for _, path := range []string{"/projects", "/projects/dev~p1", "/projects/off~q1?_background=1", "/projects/off~q1/events"} {
			getJSON(t, local.URL+"/api/v1"+path)
			st, err := mgr.Status("off")
			if err != nil || st.State != remotehost.StateIdle {
				t.Fatalf("%s woke host: %+v %v", path, st, err)
			}
		}
	}
	// The first foreground read must attempt the connection and wait for
	// the outcome. This fixture deliberately points to an unavailable port.
	code, _ := getJSON(t, local.URL+"/api/v1/projects/off~q1")
	st, _ := mgr.Status("off")
	if code != http.StatusServiceUnavailable || st.State == remotehost.StateIdle || st.State == remotehost.StateConnecting {
		t.Fatalf("foreground read: HTTP %d host %+v", code, st)
	}
}

func TestRelayOneMultiplexedProject(t *testing.T) {
	_, remote, mgr := gatewayEnv(t)
	h := NewHandler(nil, mgr, func() bool { return true })
	var got []string
	ready := false
	h.relayProject(t.Context(), "dev~p1", func() { ready = true }, func(data []byte) bool { got = append(got, string(data)); return true })
	if !ready || len(got) != 1 || !strings.Contains(got[0], "dev~p1") || !strings.Contains(got[0], "dev~t1") {
		t.Fatalf("wrong project or missing host prefix: %v", got)
	}
	if !strings.Contains(remote.last(), "/projects/p1/events?clip=true") {
		t.Fatal(remote.last())
	}
}

func TestFrameWriterAllowsStreamDeadlineOverride(t *testing.T) {
	r := gin.New()
	r.GET("/", func(c *gin.Context) {
		w := &frameWriter{ResponseWriter: c.Writer}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
			t.Errorf("clear SSE deadline: %v", err)
		}
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}
