package design

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/swagger"
)

func TestHTTPWritebackFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	manager := swagger.NewRouteManager(engine)
	api := manager.NewGroup("api", "v1", "")
	app := newTestApp(t, Options{})
	app.Register(api)
	request := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s (want %d)", method, path, w.Code, w.Body, want)
		}
		return w
	}
	request("GET", "/design/health", "", http.StatusOK)
	raw, _ := json.Marshal(evaluation(`input.title = "after"; design.writeback(input); return input;`))
	w := request("POST", "/design/evaluate", string(raw), http.StatusOK)
	var result EvaluateResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Writeback == nil {
		t.Fatal("missing proposal")
	}
	request("GET", "/design/documents/canvas", "", http.StatusNotFound)
	raw, _ = json.Marshal(result.Writeback)
	first := request("POST", "/design/writebacks", string(raw), http.StatusOK)
	retry := request("POST", "/design/writebacks", string(raw), http.StatusOK)
	if first.Body.String() != retry.Body.String() {
		t.Fatal("retry changed receipt")
	}
	request("GET", "/design/documents/canvas", "", http.StatusOK)
	result.Writeback.Key = "stale"
	raw, _ = json.Marshal(result.Writeback)
	request("POST", "/design/writebacks", string(raw), http.StatusConflict)
	for _, body := range []string{`{}`, `{"unknown":true}`, string(raw) + ` {}`, `{"target":"canvas","key":"bad","payload":`} {
		request("POST", "/design/writebacks", body, http.StatusBadRequest)
	}
	request("POST", "/design/writebacks", `{"payload":"`+strings.Repeat("x", 2*MaxPayloadBytes)+`"}`, http.StatusBadRequest)
	spec, err := manager.GenerateOpenAPI(swagger.VersionV3)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/design/health", "/design/documents/", "/design/evaluate", "/design/writebacks"} {
		if !strings.Contains(spec, path) {
			t.Fatal(fmt.Sprintf("missing OpenAPI path %s", path))
		}
	}
	request("GET", "/projects", "", http.StatusNotFound)
}
