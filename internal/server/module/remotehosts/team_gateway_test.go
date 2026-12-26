package remotehosts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/swagger"
)

// fakeTeamRemote stands in for a remote tingly-box's Team API.
type fakeTeamRemote struct {
	mu   sync.Mutex
	seen []string
	// old answers every /api/v2 path with the catch-all 404 of a tingly-box
	// from before the Team API.
	old bool
}

func (f *fakeTeamRemote) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.seen) == 0 {
		return ""
	}
	return f.seen[len(f.seen)-1]
}

func (f *fakeTeamRemote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer remote-token" {
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	}
	j := func(status int, s string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, s)
	}
	if f.old {
		j(404, `{"error":{"message":"API endpoint not found","type":"invalid_request_error","code":"not_found"}}`)
		return
	}
	switch {
	case r.URL.Path == "/api/v2/teams" && r.Method == http.MethodPost:
		j(201, `{"id":"T9","name":"New","slug":"t9","enabled":true,"is_default":false}`)
	case r.URL.Path == "/api/v2/teams":
		j(200, `{"teams":[{"id":"T1","name":"Ops","slug":"t1","enabled":true,"is_default":false},{"id":"T2","name":"Hidden","slug":"t2","enabled":true}]}`)
	case r.URL.Path == "/api/v2/teams/keys":
		j(200, `{"tokens":[{"token_id":"k1","user_id":"u1","team_id":"T1","display_name":"alice"},{"token_id":"k2","user_id":"u2","team_id":"T2"}],"total":2}`)
	case r.URL.Path == "/api/v2/teams/T1/rules":
		j(200, `{"success":true,"data":[{"uuid":"r1","scenario":"team:T1","services":[{"provider":"p1"}]}]}`)
	case r.URL.Path == "/api/v2/teams/T1/keys" && r.Method == http.MethodPost:
		j(201, `{"token":"tb-share-x","token_id":"k3","user_id":"u3","team_id":"T1"}`)
	case r.URL.Path == "/api/v2/teams/T1/keys/k1/move":
		j(200, `{"token_id":"k1","user_id":"u1","team_id":"T3"}`)
	case r.URL.Path == "/api/v2/teams/T1":
		j(200, `{"id":"T1","name":"Ops2","slug":"t1"}`)
	case r.URL.Path == "/api/v2/teams/catalog/providers":
		j(200, `{"success":true,"data":[{"uuid":"p1","name":"prov","id":"x"}]}`)
	default:
		j(404, `{"error":"team not found"}`)
	}
}

// teamGatewayEnv is this box's Team API (stub routes) behind the Team
// gateway, with host "dev" online over the fake remote, Team T1 chosen, and
// host "off" offline with Team Q1 chosen.
func teamGatewayEnv(t *testing.T) (*httptest.Server, *fakeTeamRemote, *remotehost.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	fake := &fakeTeamRemote{}
	remote := httptest.NewServer(fake)
	t.Cleanup(remote.Close)
	mgr, err := remotehost.NewManager(context.Background(), nil, filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	u, _ := url.Parse(remote.URL)
	if _, err := mgr.Add(remotehost.HostConfig{
		ID: "dev", Name: "dev-box",
		SSH:    remotehost.SSHAuth{Host: "127.0.0.1", Port: 22, User: "u", Auth: remotehost.AuthAgent},
		Remote: remotehost.Endpoint{Scheme: "http", Endpoint: u.Host},
		Teams:  []remotehost.TeamRef{{ID: "T1", Name: "Ops", Slug: "t1"}},
	}, remotehost.Secret{Token: "remote-token"}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.AttachForTesting("dev", remote.Client()); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Add(remotehost.HostConfig{
		ID: "off", Name: "off-box", Enabled: true,
		SSH:   remotehost.SSHAuth{Host: "127.0.0.1", Port: 1, User: "u", Auth: remotehost.AuthPassword},
		Teams: []remotehost.TeamRef{{ID: "Q1", Name: "Parked", Slug: "t4"}},
	}, remotehost.Secret{Token: "x", Password: "p"}); err != nil {
		t.Fatal(err)
	}

	// Only the Team side is on: the Team gateway runs on its own switch.
	h := NewHandler(nil, mgr, func() bool { return false })
	h.SetTeamsEnabled(func() bool { return true })
	r := gin.New()
	g := swagger.NewRouteManager(r).NewGroup("api", "v2", "")
	g.Router.Use(h.TeamGateway(g))
	g.GET("/teams", func(c *gin.Context) {
		c.JSON(200, gin.H{"teams": []gin.H{{"id": "L", "slug": "default", "is_default": true}}})
	}, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.POST("/teams", func(c *gin.Context) { c.JSON(201, gin.H{"local": true}) }, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.PUT("/teams/:team_id", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("team_id")}) }, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.GET("/teams/keys", func(c *gin.Context) {
		c.JSON(200, gin.H{"tokens": []gin.H{{"token_id": "lk", "team_id": "L"}}, "total": 1})
	}, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.GET("/teams/:team_id/rules", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("team_id")}) }, swagger.WithRemoteClass(swagger.RemotePlain))
	g.POST("/teams/:team_id/keys", func(c *gin.Context) { c.JSON(201, gin.H{"local": true}) }, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.PUT("/teams/:team_id/keys/:key_id/move", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) }, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.GET("/teams/catalog/providers", func(c *gin.Context) { c.JSON(200, gin.H{"local": true}) }, swagger.WithRemoteClass(swagger.RemotePlain))
	local := httptest.NewServer(r)
	t.Cleanup(local.Close)
	return local, fake, mgr
}

func send(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestTeamGatewayDispatchesByTeamID(t *testing.T) {
	local, fake, _ := teamGatewayEnv(t)

	// A remote Team's route goes to its host with the host's own id; only
	// Team ids come back prefixed (rule and provider ids stay the host's).
	code, body := send(t, "GET", local.URL+"/api/v2/teams/dev~T1/rules", "")
	if code != 200 || !strings.Contains(fake.last(), "GET /api/v2/teams/T1/rules") {
		t.Fatalf("rules: %d %s / %s", code, body, fake.last())
	}
	if !strings.Contains(body, `"uuid":"r1"`) || !strings.Contains(body, `"provider":"p1"`) || strings.Contains(body, "dev~r1") {
		t.Fatalf("rule ids must stay the host's: %s", body)
	}

	// A Team object's own id is prefixed.
	_, body = send(t, "PUT", local.URL+"/api/v2/teams/dev~T1", `{"name":"Ops2"}`)
	if !strings.Contains(body, `"id":"dev~T1"`) {
		t.Fatalf("team update: %s", body)
	}

	// A created key's team_id is prefixed; the key string an older host still
	// answers as token_id never passes (.design/team.md §14), `token` does, once.
	_, body = send(t, "POST", local.URL+"/api/v2/teams/dev~T1/keys", `{"display_name":"bob","team_id":"dev~T1"}`)
	if !strings.Contains(body, `"team_id":"dev~T1"`) || strings.Contains(body, "token_id") || !strings.Contains(body, `"token":"tb-share-x"`) {
		t.Fatalf("key create: %s", body)
	}
	if !strings.Contains(fake.last(), `"team_id":"T1"`) {
		t.Fatalf("the body's Team id must be the host's: %s", fake.last())
	}

	// ?host= reaches a route that names no Team.
	_, body = send(t, "GET", local.URL+"/api/v2/teams/catalog/providers?host=dev", "")
	if !strings.Contains(body, `"uuid":"p1"`) || strings.Contains(body, "dev~") {
		t.Fatalf("catalog: %s", body)
	}

	// This box's Teams are untouched.
	if _, body = send(t, "GET", local.URL+"/api/v2/teams/L/rules", ""); !strings.Contains(body, `"local":"L"`) {
		t.Fatalf("local: %s", body)
	}
}

func TestTeamGatewayRefuses(t *testing.T) {
	local, fake, _ := teamGatewayEnv(t)
	// Moving a key to another host's Team: one request, one machine.
	if code, body := send(t, "PUT", local.URL+"/api/v2/teams/dev~T1/keys/k1/move", `{"team_id":"off~Q1"}`); code != 400 {
		t.Fatalf("cross-host move = %d %s", code, body)
	}
	// Within the host it goes through.
	if code, _ := send(t, "PUT", local.URL+"/api/v2/teams/dev~T1/keys/k1/move", `{"team_id":"dev~T3"}`); code != 200 || !strings.Contains(fake.last(), `"team_id":"T3"`) {
		t.Fatalf("same-host move = %d / %s", code, fake.last())
	}
	// An offline host's Team: 503 with its state, nothing forwarded.
	if code, _ := send(t, "GET", local.URL+"/api/v2/teams/off~Q1/rules", ""); code != http.StatusServiceUnavailable && code != http.StatusBadGateway {
		t.Fatalf("offline host = %d", code)
	}
	// A host from before the Team API: a clear 501, not a confusing 404.
	fake.old = true
	if code, body := send(t, "GET", local.URL+"/api/v2/teams/dev~T1/rules", ""); code != http.StatusNotImplemented || !strings.Contains(body, "no Team API") {
		t.Fatalf("old host = %d %s", code, body)
	}
}

func TestTeamGatewayMergesTeamsAndKeys(t *testing.T) {
	local, _, _ := teamGatewayEnv(t)

	_, body := send(t, "GET", local.URL+"/api/v2/teams", "")
	var teams struct {
		Teams []map[string]any `json:"teams"`
	}
	if err := json.Unmarshal([]byte(body), &teams); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, tm := range teams.Teams {
		ids = append(ids, tm["id"].(string))
	}
	// This box's, the chosen online one (not the unchosen T2), and the
	// offline host's chosen Team as a row from its last known name.
	if strings.Join(ids, ",") != "L,dev~T1,off~Q1" {
		t.Fatalf("merged teams = %v (%s)", ids, body)
	}
	if teams.Teams[1]["origin"].(map[string]any)["host_id"] != "dev" || teams.Teams[2]["name"] != "Parked" {
		t.Fatalf("origins: %s", body)
	}

	_, body = send(t, "GET", local.URL+"/api/v2/teams/keys", "")
	// A remote key's string (an older host lists it as token_id) is dropped.
	if !strings.Contains(body, `"team_id":"dev~T1"`) || strings.Contains(body, `"token_id":"k2"`) || strings.Contains(body, `"token_id":"k1"`) || !strings.Contains(body, `"total":2`) {
		t.Fatalf("merged keys: %s", body)
	}
}

func TestTeamGatewayChoosesATeamItCreates(t *testing.T) {
	local, _, mgr := teamGatewayEnv(t)
	code, body := send(t, "POST", local.URL+"/api/v2/teams?host=dev", `{"name":"New"}`)
	if code != 201 || !strings.Contains(body, `"id":"dev~T9"`) {
		t.Fatalf("create: %d %s", code, body)
	}
	st, _ := mgr.Status("dev")
	if len(st.Teams) != 2 || st.Teams[1].ID != "T9" || st.Teams[1].Slug != "t9" {
		t.Fatalf("chosen teams = %+v", st.Teams)
	}
}

// TestRouteTableMatchesTeams: the Team gateway's table is exactly the Team
// API in the root openapi.json, so a new Team route is refused for remote
// hosts until it is classified here, and a removed one does not linger.
func TestRouteTableMatchesTeams(t *testing.T) {
	raw, err := os.ReadFile("../../../../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for path, ops := range spec.Paths {
		if path != teamsPrefix && !strings.HasPrefix(path, teamsPrefix+"/") {
			continue
		}
		for method := range ops {
			key := strings.ToUpper(method) + " " + path
			seen[key] = true
			if teamRoutes[key] == 0 {
				t.Errorf("%s is not classified in teamRoutes", key)
			}
		}
	}
	for key := range teamRoutes {
		if !seen[key] {
			t.Errorf("%s is in teamRoutes but not in the Team API", key)
		}
	}
}

// TestTeamIDFieldsAreClassified: of the Team API's answers, only Team ids
// carry the host (G2). A response field named team_id anywhere, or a Team
// object's id, is prefixed; this checks that every rewritten route's answer
// schema names no other id-like field the page would send back on its own.
func TestTeamIDFieldsAreClassified(t *testing.T) {
	raw, err := os.ReadFile("../../../../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	for key, class := range teamRoutes {
		if class != routeRewrite {
			continue
		}
		method, path, _ := strings.Cut(key, " ")
		op, _ := spec["paths"].(map[string]any)[path].(map[string]any)[strings.ToLower(method)].(map[string]any)
		if op == nil {
			t.Errorf("%s: not in openapi.json", key)
			continue
		}
		gin := strings.NewReplacer("{team_id}", ":team_id").Replace(path)
		fields := collectFields(spec, op["responses"], map[string]bool{})
		hasTeam := fields["team_id"] || (teamObjectRoutes[gin] && fields["id"])
		if !hasTeam {
			t.Errorf("%s is routeRewrite but its answer names no Team id; make it routePlain", key)
		}
	}
}

// collectFields gathers every property name reachable from v in the spec.
func collectFields(spec map[string]any, v any, seenRef map[string]bool) map[string]bool {
	out := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if ref, ok := t["$ref"].(string); ok && !seenRef[ref] {
				seenRef[ref] = true
				name := ref[strings.LastIndex(ref, "/")+1:]
				walk(spec["components"].(map[string]any)["schemas"].(map[string]any)[name])
			}
			if props, ok := t["properties"].(map[string]any); ok {
				for k := range props {
					out[k] = true
				}
			}
			for _, child := range t {
				walk(child)
			}
		case []any:
			for _, child := range t {
				walk(child)
			}
		}
	}
	walk(v)
	return out
}

// TestTeamGatewayFollowsItsOwnSwitch: with only the Projects side on, a
// remote Team id is not forwarded (the Team side has its own switch), and
// the host API itself stays on.
func TestTeamGatewayFollowsItsOwnSwitch(t *testing.T) {
	_, fake, mgr := teamGatewayEnv(t)
	h := NewHandler(nil, mgr, func() bool { return true })
	if h.teamsOn() || !h.projectsOn() {
		t.Fatal("switches")
	}
	r := gin.New()
	tg := swagger.NewRouteManager(r).NewGroup("api", "v2", "")
	tg.Router.Use(h.TeamGateway(tg))
	tg.GET("/teams/:team_id/rules", func(c *gin.Context) { c.JSON(200, gin.H{"local": c.Param("team_id")}) }, swagger.WithRemoteClass(swagger.RemotePlain))
	srv := httptest.NewServer(r)
	defer srv.Close()
	before := fake.last()
	if _, body := send(t, "GET", srv.URL+"/api/v2/teams/dev~T1/rules", ""); !strings.Contains(body, `"local":"dev~T1"`) || fake.last() != before {
		t.Fatalf("team side off must not forward: %s", body)
	}
	h.SetTeamsEnabled(func() bool { return true })
	g := gin.New()
	g.Use(h.gate)
	g.GET("/x", func(c *gin.Context) { c.Status(204) })
	h2 := NewHandler(nil, mgr, func() bool { return false })
	h2.SetTeamsEnabled(func() bool { return true })
	g2 := gin.New()
	g2.Use(h2.gate)
	g2.GET("/x", func(c *gin.Context) { c.Status(204) })
	rec := httptest.NewRecorder()
	g2.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 204 {
		t.Fatalf("host API with only the Team side on = %d", rec.Code)
	}
}

// An older host's key objects lose their string but keep a hint; an answer
// with no key in it is untouched (.design/team.md §14).
func TestHideKeyStrings(t *testing.T) {
	out := string(hideKeyStrings([]byte(`{"tokens":[{"token_id":"tb-share-0123456789abcdef","team_id":"T1"}],"total":1}`)))
	if strings.Contains(out, "0123456789abcdef") || strings.Contains(out, "token_id") || !strings.Contains(out, `"hint":"tb-share-…cdef"`) || !strings.Contains(out, `"total":1`) {
		t.Fatalf("hideKeyStrings = %s", out)
	}
	same := []byte(`{"key_id":"7","hint":"tb-share-…cdef"}`)
	if got := hideKeyStrings(same); string(got) != string(same) {
		t.Fatalf("a current host's answer changed: %s", got)
	}
}
