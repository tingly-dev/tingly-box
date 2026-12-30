package sharing

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func sharingRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func TestHandler_CreateListAndMoveTeamToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager, err := db.NewStoreManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	teamA, err := manager.Team().Create("Team A")
	if err != nil {
		t.Fatal(err)
	}
	teamB, err := manager.Team().Create("Team B")
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(manager.APIToken())
	router := gin.New()
	router.POST("/tokens", h.Create)
	router.GET("/tokens", h.List)
	router.PUT("/tokens/:token_id/team", h.MoveToTeam)

	created := sharingRequest(router, http.MethodPost, "/tokens", `{"display_name":"CI","team_id":"`+teamA.ID+`"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", created.Code, created.Body.String())
	}
	var createResponse TokenCreateResponse
	if err := json.Unmarshal(created.Body.Bytes(), &createResponse); err != nil {
		t.Fatal(err)
	}
	if createResponse.TeamID != teamA.ID {
		t.Fatalf("created team = %q, want %q", createResponse.TeamID, teamA.ID)
	}

	listA := sharingRequest(router, http.MethodGet, "/tokens?team_id="+teamA.ID, "")
	var listResponse TokenListResponse
	if err := json.Unmarshal(listA.Body.Bytes(), &listResponse); err != nil {
		t.Fatal(err)
	}
	if listA.Code != http.StatusOK || listResponse.Total != 1 || listResponse.Tokens[0].TeamID != teamA.ID {
		t.Fatalf("team A list = %d %+v", listA.Code, listResponse)
	}

	moved := sharingRequest(router, http.MethodPut, "/tokens/"+createResponse.Token+"/team", `{"team_id":"`+teamB.ID+`"}`)
	if moved.Code != http.StatusOK {
		t.Fatalf("move status = %d: %s", moved.Code, moved.Body.String())
	}
	var movedInfo APITokenInfo
	if err := json.Unmarshal(moved.Body.Bytes(), &movedInfo); err != nil {
		t.Fatal(err)
	}
	if movedInfo.TeamID != teamB.ID {
		t.Fatalf("moved team = %q, want %q", movedInfo.TeamID, teamB.ID)
	}

	listA = sharingRequest(router, http.MethodGet, "/tokens?team_id="+teamA.ID, "")
	if err := json.Unmarshal(listA.Body.Bytes(), &listResponse); err != nil {
		t.Fatal(err)
	}
	if listResponse.Total != 0 {
		t.Fatalf("old team total = %d, want 0", listResponse.Total)
	}

	if err := manager.Team().SetEnabled(teamA.ID, false); err != nil {
		t.Fatal(err)
	}
	rejected := sharingRequest(router, http.MethodPut, "/tokens/"+createResponse.Token+"/team", `{"team_id":"`+teamA.ID+`"}`)
	if rejected.Code != http.StatusConflict {
		t.Fatalf("move to disabled team status = %d: %s", rejected.Code, rejected.Body.String())
	}
}

func TestHandler_PermissionsArePerAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager, err := db.NewStoreManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	h := NewHandler(manager.APIToken())
	router := gin.New()
	router.POST("/tokens", h.Create)
	router.GET("/tokens", h.List)
	router.PUT("/tokens/:token_id/permissions/:permission", h.GrantPermission)
	router.DELETE("/tokens/:token_id/permissions/:permission", h.RevokePermission)

	create := func(name string) TokenCreateResponse {
		rec := sharingRequest(router, http.MethodPost, "/tokens", `{"display_name":"`+name+`"}`)
		var resp TokenCreateResponse
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &resp) != nil {
			t.Fatalf("create %s: %d %s", name, rec.Code, rec.Body.String())
		}
		return resp
	}
	first := create("First")
	second := create("Second")

	granted := sharingRequest(router, http.MethodPut, "/tokens/"+first.Token+"/permissions/quota.read", "")
	if granted.Code != http.StatusOK {
		t.Fatalf("grant status = %d: %s", granted.Code, granted.Body.String())
	}
	var afterGrant APITokenInfo
	if err := json.Unmarshal(granted.Body.Bytes(), &afterGrant); err != nil {
		t.Fatal(err)
	}
	if len(afterGrant.Permissions) != 1 || afterGrant.Permissions[0] != string(typ.PermissionQuotaRead) {
		t.Fatalf("permissions after grant = %v", afterGrant.Permissions)
	}

	var list TokenListResponse
	if rec := sharingRequest(router, http.MethodGet, "/tokens", ""); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	// Lists name keys by key_id and show a hint, never the key string (.design/team.md §14).
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), first.Token) || strings.Contains(string(raw), "token_id") {
		t.Fatalf("list carries a key string: %s", raw)
	}
	byID := map[string]APITokenInfo{}
	for _, token := range list.Tokens {
		byID[token.KeyID] = token
	}
	if len(byID[first.KeyID].Permissions) != 1 {
		t.Fatalf("granted account permissions = %v", byID[first.KeyID].Permissions)
	}
	if len(byID[second.KeyID].Permissions) != 0 {
		t.Fatalf("permission leaked to the other account: %v", byID[second.KeyID].Permissions)
	}

	revoked := sharingRequest(router, http.MethodDelete, "/tokens/"+first.Token+"/permissions/quota.read", "")
	if revoked.Code != http.StatusOK {
		t.Fatalf("revoke status = %d: %s", revoked.Code, revoked.Body.String())
	}
	var afterRevoke APITokenInfo
	if err := json.Unmarshal(revoked.Body.Bytes(), &afterRevoke); err != nil {
		t.Fatal(err)
	}
	if len(afterRevoke.Permissions) != 0 {
		t.Fatalf("permissions after revoke = %v", afterRevoke.Permissions)
	}

	if got := sharingRequest(router, http.MethodPut, "/tokens/"+first.Token+"/permissions/not_a_permission", "").Code; got != http.StatusBadRequest {
		t.Fatalf("unknown permission status = %d, want 400", got)
	}
	if got := sharingRequest(router, http.MethodPut, "/tokens/missing/permissions/quota.read", "").Code; got != http.StatusNotFound {
		t.Fatalf("unknown account status = %d, want 404", got)
	}
}
