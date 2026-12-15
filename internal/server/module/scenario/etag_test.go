package scenario

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestGetScenarioDescriptors_Revalidates pins the boot-read contract: the
// descriptors endpoint carries an ETag, and a second read that echoes it costs
// a 304 with no body.
func TestGetScenarioDescriptors_Revalidates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/scenario-descriptors", NewHandler(nil, nil).GetScenarioDescriptors)

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/scenario-descriptors", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("first read status = %d: %s", first.Code, first.Body.String())
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on the first read")
	}

	req := httptest.NewRequest(http.MethodGet, "/scenario-descriptors", nil)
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
