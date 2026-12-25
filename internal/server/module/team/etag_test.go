package team

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/db"
)

// TestHandler_ListRevalidates pins the boot-read contract: the teams list
// carries an ETag, an unchanged read is a 304 with no body, and creating a
// team makes the next conditional read a full 200 with a new ETag.
func TestHandler_ListRevalidates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager, err := db.NewStoreManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	h := NewHandler(manager.Team(), nil)
	router := gin.New()
	router.GET("/teams", h.List)
	router.POST("/teams", h.Create)

	list := func(ifNoneMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/teams", nil)
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	first := list("")
	if first.Code != http.StatusOK {
		t.Fatalf("first read status = %d: %s", first.Code, first.Body.String())
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on the first read")
	}

	unchanged := list(tag)
	if unchanged.Code != http.StatusNotModified {
		t.Fatalf("unchanged read status = %d, want 304", unchanged.Code)
	}

	created := performRequest(router, http.MethodPost, "/teams", `{"name":"Research"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", created.Code, created.Body.String())
	}

	changed := list(tag)
	if changed.Code != http.StatusOK {
		t.Fatalf("changed read status = %d, want 200", changed.Code)
	}
	if got := changed.Header().Get("ETag"); got == tag {
		t.Errorf("ETag did not change after creating a team: %q", got)
	}
	var body TeamListResponse
	if err := json.Unmarshal(changed.Body.Bytes(), &body); err != nil {
		t.Fatalf("changed body is not JSON: %v", err)
	}
	var names []string
	for _, team := range body.Teams {
		names = append(names, team.Name)
	}
	if len(names) != 2 {
		t.Errorf("teams after create = %v, want 2", names)
	}
}
