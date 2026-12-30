package info

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/constant"
)

// The handler owns one Checker: its cache must survive across requests, or
// every page load does a registry round trip. With the cache primed here the
// route must answer from it — a per-request Checker would instead reach the
// network (and in CI, most likely fail).
func TestHandlerKeepsOneVersionChecker(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(Options{Version: "0.1.0"})
	if h.checker == nil {
		t.Fatal("handler must own a version checker")
	}
	h.checker.cache.latestVersion = "9.9.9"
	h.checker.cache.checkTime = time.Now()

	r := gin.New()
	r.GET("/api/v1/info/version/check", h.GetLatestVersion)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/info/version/check", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200 (body %s)", i, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"latest_version":"9.9.9"`) {
			t.Errorf("request %d: body should carry the cached version, got: %s", i, w.Body.String())
		}
	}
}

func TestHealthCarriesServiceAndInstanceHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/info/health", NewHandler(Options{Version: "v", ConfigFile: "/cfg", ConfigDir: "/dir", LaunchSource: "binary", InstanceToken: "tok-123"}).GetHealthInfo)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/info/health", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get(constant.HealthServiceHeader); got != constant.HealthServiceName {
		t.Errorf("%s = %q, want %q", constant.HealthServiceHeader, got, constant.HealthServiceName)
	}
	if got := w.Header().Get(constant.HealthInstanceHeader); got != "tok-123" {
		t.Errorf("%s = %q, want tok-123", constant.HealthInstanceHeader, got)
	}
	if !strings.Contains(w.Body.String(), `"service":"tingly-box"`) {
		t.Errorf("body should name the service, got: %s", w.Body.String())
	}
}

// Without an instance token (a server started by a call site that did not ask
// for one) the header is absent rather than empty.
func TestHealthOmitsInstanceHeaderWhenUnset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/info/health", NewHandler(Options{Version: "v", ConfigFile: "/cfg", ConfigDir: "/dir", LaunchSource: "binary"}).GetHealthInfo)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/info/health", nil))

	if got := w.Header().Get(constant.HealthInstanceHeader); got != "" {
		t.Errorf("%s = %q, want empty", constant.HealthInstanceHeader, got)
	}
	if got := w.Header().Get(constant.HealthServiceHeader); got != constant.HealthServiceName {
		t.Errorf("%s = %q, want %q", constant.HealthServiceHeader, got, constant.HealthServiceName)
	}
}
