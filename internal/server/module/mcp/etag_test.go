package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestGetMCPRuntimeConfig_Revalidates pins the boot-read contract: the MCP
// config carries an ETag, an unchanged read is a 304 with no body, and a
// config change makes the next conditional read a full 200 with a new ETag.
func TestGetMCPRuntimeConfig_Revalidates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(cfg)
	router := gin.New()
	router.GET("/mcp/config", h.GetMCPRuntimeConfig)

	read := func(ifNoneMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/mcp/config", nil)
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	first := read("")
	if first.Code != http.StatusOK {
		t.Fatalf("first read status = %d: %s", first.Code, first.Body.String())
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on the first read")
	}

	if got := read(tag).Code; got != http.StatusNotModified {
		t.Fatalf("unchanged read status = %d, want 304", got)
	}

	if _, err := cfg.UpdateMCPRuntimeConfig(func(m *typ.MCPRuntimeConfig) error {
		m.RequestTimeout = 45
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	changed := read(tag)
	if changed.Code != http.StatusOK {
		t.Fatalf("changed read status = %d, want 200", changed.Code)
	}
	if got := changed.Header().Get("ETag"); got == tag {
		t.Errorf("ETag did not change after the config edit: %q", got)
	}
	var body MCPRuntimeConfigResponse
	if err := json.Unmarshal(changed.Body.Bytes(), &body); err != nil {
		t.Fatalf("changed body is not JSON: %v", err)
	}
	if body.Config == nil || body.Config.RequestTimeout != 45 {
		t.Errorf("changed config = %+v, want request_timeout 45", body.Config)
	}
}
