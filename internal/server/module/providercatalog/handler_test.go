package providercatalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/catalog"
)

// TestListProviderCatalogs_Revalidates pins the boot-read contract: the
// provider catalog carries an ETag, and a second read that echoes it costs a
// 304 with no body.
func TestListProviderCatalogs_Revalidates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager := catalog.NewProviderCatalogManager()
	if err := manager.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(manager)
	router := gin.New()
	router.GET("/provider-catalog", h.ListProviderCatalogs)

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/provider-catalog", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("first read status = %d: %s", first.Code, first.Body.String())
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on the first read")
	}
	var body ProviderCatalogResponse
	if err := json.Unmarshal(first.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if !body.Success || len(body.Data) == 0 {
		t.Fatalf("catalog body = %+v, want success with embedded templates", body)
	}

	req := httptest.NewRequest(http.MethodGet, "/provider-catalog", nil)
	req.Header.Set("If-None-Match", tag)
	second := httptest.NewRecorder()
	router.ServeHTTP(second, req)

	if second.Code != http.StatusNotModified {
		t.Fatalf("revalidated read status = %d, want 304", second.Code)
	}
	if second.Body.Len() != 0 {
		t.Errorf("304 carried a body: %q", second.Body.String())
	}
}
