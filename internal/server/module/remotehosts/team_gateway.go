package remotehosts

// The Team gateway (.design/team-remote-hosts.md §3): the engine's second
// API. A Team of a remote host is `<host>~<team_id>`; a request naming one
// goes to that host's /api/v2/teams, and only Team ids carry the host on the
// way back (G2). The Team list and the all-Teams key list are this box's
// merged with each host's chosen Teams (G3, G4).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/server/module/sharing"
	"github.com/tingly-dev/tingly-box/swagger"
)

var (
	teamIDFields   = map[string]bool{"team_id": true}
	teamObjFields  = map[string]bool{"team_id": true, "id": true}
	teamsPrefix    = "/api/v2/teams"
	teamsTooOldMsg = "this host's tingly-box has no Team API (/api/v2/teams); update it to manage its Teams here"
)

// hideKeyString turns an older host's key object (its string as token_id, no
// key_id) into what this box answers: a hint, no string (.design/team.md §14).
// Such a key has no key_id, so it can be listed but not acted on.
func hideKeyString(k map[string]any) {
	s, ok := k["token_id"].(string)
	if !ok {
		return
	}
	if _, has := k["hint"]; !has {
		k["hint"] = sharing.KeyHint(s)
	}
	delete(k, "token_id")
}

// hideKeyStrings applies hideKeyString to every object of a key route's answer.
func hideKeyStrings(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"token_id"`)) {
		return body
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return body
	}
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			hideKeyString(t)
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
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

// teamObjectRoutes answer Team objects, whose own `id` is a Team id.
var teamObjectRoutes = map[string]bool{
	"/api/v2/teams":                    true,
	"/api/v2/teams/:team_id":           true,
	"/api/v2/teams/:team_id/enable":    true,
	"/api/v2/teams/:team_id/disable":   true,
	"/api/v2/teams/:team_id/duplicate": true,
}

// teamsAPI is the Team policy.
func (h *Handler) teamsAPI(group *swagger.RouteGroup) *gatewayAPI {
	return &gatewayAPI{
		group: group,
		prefix: func(c *gin.Context, host string, body []byte) []byte {
			if strings.Contains(c.FullPath(), "/keys") {
				body = hideKeyStrings(body)
			}
			if teamObjectRoutes[c.FullPath()] {
				return remotehost.PrefixFields(host, body, teamObjFields)
			}
			return remotehost.PrefixFields(host, body, teamIDFields)
		},
		// A body naming another host's Team (moving a key across machines)
		// is refused here rather than left to the remote's "not found".
		checkBody: func(c *gin.Context, host string, body []byte) bool {
			if other := foreignHost(h, host, body); other != "" {
				apierr.Message(c, http.StatusBadRequest, "one request addresses one machine")
				return false
			}
			return true
		},
		// A host from before /api/v2/teams answers its catch-all 404 ("API
		// endpoint not found"), not a Team route's own 404.
		refuse: func(c *gin.Context, resp *http.Response) bool {
			if resp.StatusCode != http.StatusNotFound {
				return false
			}
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			if !isCatchAll404(raw) {
				return false
			}
			apierr.Message(c, http.StatusNotImplemented, teamsTooOldMsg)
			return true
		},
		created: func(c *gin.Context, host string, raw []byte) {
			if c.Request.Method != http.MethodPost {
				return
			}
			if p := c.FullPath(); p == teamsPrefix || p == teamsPrefix+"/:team_id/duplicate" {
				h.chooseCreatedTeam(host, raw)
			}
		},
	}
}

// isCatchAll404 is tingly-box's answer to a path no route matches.
func isCatchAll404(raw []byte) bool {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	return json.Unmarshal(raw, &body) == nil && body.Error.Code == "not_found" && body.Error.Message == "API endpoint not found"
}

// TeamGateway is the middleware Team's routes run after user auth, for the
// group it is installed on (see Gateway).
func (h *Handler) TeamGateway(group *swagger.RouteGroup) gin.HandlerFunc {
	api := h.teamsAPI(group)
	return func(c *gin.Context) { h.teamGateway(c, api) }
}

func (h *Handler) teamGateway(c *gin.Context, api *gatewayAPI) {
	if !h.teamsOn() || h.mgr == nil {
		c.Next()
		return
	}
	if h.dispatch(c, api) {
		return
	}
	if c.Request.Method == http.MethodGet {
		switch c.Request.URL.Path {
		case teamsPrefix:
			h.mergeTeams(c)
			return
		case teamsPrefix + "/keys":
			h.mergeTeamKeys(c)
			return
		}
	}
	c.Next()
}

// foreignHost is a host other than host named by a whole string of the body.
func foreignHost(h *Handler, host string, body []byte) string {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	var found string
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case string:
			if other, _, ok := remotehost.SplitID(t); ok && other != host && found == "" {
				if _, err := h.mgr.Status(other); err == nil {
					found = other
				}
			}
		case map[string]any:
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
	return found
}

// chosenTeams is a host's chosen Teams by the host's own ids.
func chosenTeams(st remotehost.RemoteHostStatus) map[string]remotehost.TeamRef {
	out := make(map[string]remotehost.TeamRef, len(st.Teams))
	for _, t := range st.Teams {
		out[t.ID] = t
	}
	return out
}

// chooseCreatedTeam adds a Team created on host through the gateway to the
// host's chosen Teams, so it is in the list the page goes to next.
func (h *Handler) chooseCreatedTeam(host string, raw []byte) {
	var t struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		IsDefault bool   `json:"is_default"`
	}
	if json.Unmarshal(raw, &t) != nil || t.ID == "" {
		return
	}
	st, err := h.mgr.Status(host)
	if err != nil {
		return
	}
	if _, ok := chosenTeams(st)[t.ID]; ok {
		return
	}
	refs := append(append([]remotehost.TeamRef(nil), st.Teams...), remotehost.TeamRef{ID: t.ID, Name: t.Name, Slug: t.Slug, IsDefault: t.IsDefault})
	if _, err := h.mgr.SetTeams(host, refs); err == nil {
		_ = h.persist()
	}
}

// localAnswer runs this box's handler and holds its JSON object answer; ok is
// false (and the answer already sent) when it is not a 200 object.
func localAnswer(c *gin.Context) (map[string]json.RawMessage, bool) {
	c.Request.Header.Del("If-None-Match") // the merged body is not this box's
	rec := &bufferWriter{ResponseWriter: c.Writer, header: http.Header{}, status: http.StatusOK}
	c.Writer = rec
	c.Next()
	c.Writer = rec.ResponseWriter
	var local map[string]json.RawMessage
	if rec.status != http.StatusOK || json.Unmarshal(rec.body.Bytes(), &local) != nil {
		rec.replay()
		return nil, false
	}
	return local, true
}

func writeMerged(c *gin.Context, body map[string]json.RawMessage) {
	out, _ := json.Marshal(body)
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write(out)
}

// eachTeamHost runs fn for every host with chosen Teams, in parallel, and
// returns their results in host order.
func (h *Handler) eachTeamHost(fn func(st remotehost.RemoteHostStatus, refs map[string]remotehost.TeamRef) []json.RawMessage) []json.RawMessage {
	hosts := h.mgr.List()
	parts := make([][]json.RawMessage, len(hosts))
	var wg sync.WaitGroup
	for i, st := range hosts {
		refs := chosenTeams(st)
		if len(refs) == 0 {
			continue
		}
		wg.Add(1)
		go func(i int, st remotehost.RemoteHostStatus) {
			defer wg.Done()
			parts[i] = fn(st, refs)
		}(i, st)
	}
	wg.Wait()
	var out []json.RawMessage
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// remoteList reads key from the host's answer to path; nil when the host is
// not online or does not answer.
func (h *Handler) remoteList(ctx context.Context, st remotehost.RemoteHostStatus, path, rawQuery, key string) []map[string]any {
	if st.State != remotehost.StateOnline {
		return nil
	}
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := h.mgr.RoundTrip(rctx, st.ID, http.MethodGet, path, rawQuery, http.Header{"Accept": {"application/json"}}, nil, 0)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var body map[string]json.RawMessage
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return nil
	}
	var items []map[string]any
	if json.Unmarshal(body[key], &items) != nil {
		return nil
	}
	return items
}

// mergeTeams answers this box's Teams plus each host's chosen ones, ids
// prefixed, each with its origin. A chosen Team the host does not list now
// (offline, gone, too old) stays as a row from the last known name, marked by
// its origin's state.
func (h *Handler) mergeTeams(c *gin.Context) {
	local, ok := localAnswer(c)
	if !ok {
		return
	}
	var teams []json.RawMessage
	_ = json.Unmarshal(local["teams"], &teams)
	teams = append(teams, h.eachTeamHost(func(st remotehost.RemoteHostStatus, refs map[string]remotehost.TeamRef) []json.RawMessage {
		origin := Origin{HostID: st.ID, HostName: st.Name, State: string(st.State)}
		listed := h.remoteList(c.Request.Context(), st, teamsPrefix, "", "teams")
		seen := map[string]bool{}
		var out []json.RawMessage
		for _, t := range listed {
			id, _ := t["id"].(string)
			if _, ok := refs[id]; !ok {
				continue
			}
			seen[id] = true
			t["id"] = remotehost.RemoteID(st.ID, id)
			t["origin"] = origin
			b, _ := json.Marshal(t)
			out = append(out, b)
		}
		for _, ref := range st.Teams {
			if seen[ref.ID] {
				continue
			}
			b, _ := json.Marshal(map[string]any{
				"id": remotehost.RemoteID(st.ID, ref.ID), "name": ref.Name, "slug": ref.Slug,
				"is_default": ref.IsDefault, "enabled": false, "origin": origin,
				"missing": st.State == remotehost.StateOnline && listed != nil,
			})
			out = append(out, b)
		}
		return out
	})...)
	merged, _ := json.Marshal(teams)
	local["teams"] = merged
	writeMerged(c, local)
}

// mergeTeamKeys answers this box's keys plus those of each host's chosen
// Teams (team_id prefixed, each with its origin).
func (h *Handler) mergeTeamKeys(c *gin.Context) {
	local, ok := localAnswer(c)
	if !ok {
		return
	}
	var tokens []json.RawMessage
	_ = json.Unmarshal(local["tokens"], &tokens)
	var total int
	_ = json.Unmarshal(local["total"], &total)
	remote := h.eachTeamHost(func(st remotehost.RemoteHostStatus, refs map[string]remotehost.TeamRef) []json.RawMessage {
		origin := Origin{HostID: st.ID, HostName: st.Name, State: string(st.State)}
		var out []json.RawMessage
		for _, k := range h.remoteList(c.Request.Context(), st, teamsPrefix+"/keys", "limit=500", "tokens") {
			team, _ := k["team_id"].(string)
			if _, ok := refs[team]; !ok {
				continue
			}
			k["team_id"] = remotehost.RemoteID(st.ID, team)
			k["origin"] = origin
			hideKeyString(k)
			b, _ := json.Marshal(k)
			out = append(out, b)
		}
		return out
	})
	tokens = append(tokens, remote...)
	merged, _ := json.Marshal(tokens)
	local["tokens"] = merged
	local["total"], _ = json.Marshal(total + len(remote))
	writeMerged(c, local)
}
