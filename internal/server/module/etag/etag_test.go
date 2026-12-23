package etag

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func request(t *testing.T, handler gin.HandlerFunc, ifNoneMatch string) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	router.GET("/resource", handler)

	req := httptest.NewRequest(http.MethodGet, "/resource", nil)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestJSON_AddsValidatorAndAllowsRevalidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	load := func() gin.HandlerFunc {
		return func(c *gin.Context) {
			JSON(c, http.StatusOK, gin.H{"success": true, "data": []string{"a", "b"}})
		}
	}

	first := request(t, load(), "")
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", first.Code)
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on the first response")
	}
	if got := first.Header().Get("Cache-Control"); got != cacheControl {
		t.Errorf("Cache-Control = %q, want %q", got, cacheControl)
	}
	if got := first.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	var body map[string]any
	if err := json.Unmarshal(first.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["success"] != true {
		t.Errorf("body = %s", first.Body.String())
	}

	second := request(t, load(), tag)
	if second.Code != http.StatusNotModified {
		t.Fatalf("revalidation status = %d, want 304", second.Code)
	}
	if second.Body.Len() != 0 {
		t.Errorf("304 carried a body: %q", second.Body.String())
	}
	if got := second.Header().Get("ETag"); got != tag {
		t.Errorf("304 ETag = %q, want %q", got, tag)
	}
	if got := second.Header().Get("Cache-Control"); got != cacheControl {
		t.Errorf("304 Cache-Control = %q, want %q", got, cacheControl)
	}
}

func TestJSON_ChangedResourceIsANewRepresentation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	value := "a"
	handler := func(c *gin.Context) {
		JSON(c, http.StatusOK, gin.H{"value": value})
	}

	first := request(t, handler, "")
	tag := first.Header().Get("ETag")
	value = "b"

	changed := request(t, handler, tag)
	if changed.Code != http.StatusOK {
		t.Fatalf("changed status = %d, want 200", changed.Code)
	}
	if got := changed.Header().Get("ETag"); got == tag {
		t.Errorf("ETag did not change with the body: %q", got)
	}
	if got := changed.Body.String(); got != `{"value":"b"}` {
		t.Errorf("changed body = %q", got)
	}
}

func TestJSON_IfNoneMatchForms(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := func(c *gin.Context) { JSON(c, http.StatusOK, gin.H{"value": 1}) }
	tag := request(t, handler, "").Header().Get("ETag")

	for name, header := range map[string]string{
		"strong":     tag,
		"weak":       "W/" + tag,
		"any":        "*",
		"list":       `"stale", ` + tag,
		"whitespace": "  " + tag + " ",
	} {
		t.Run(name, func(t *testing.T) {
			if got := request(t, handler, header).Code; got != http.StatusNotModified {
				t.Errorf("If-None-Match %q status = %d, want 304", header, got)
			}
		})
	}

	for name, header := range map[string]string{
		"other":     `"stale"`,
		"different": `"` + tag[1:len(tag)-1] + `0"`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := request(t, handler, header)
			if rec.Code != http.StatusOK {
				t.Errorf("If-None-Match %q status = %d, want 200", header, rec.Code)
			}
			if rec.Body.Len() == 0 {
				t.Error("200 without a body")
			}
		})
	}
}

func TestJSON_ErrorsAreNotCacheable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := request(t, func(c *gin.Context) {
		JSON(c, http.StatusInternalServerError, gin.H{"success": false, "error": "boom"})
	}, "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := rec.Header().Get("ETag"); got != "" {
		t.Errorf("ETag on an error response: %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "" {
		t.Errorf("Cache-Control on an error response: %q", got)
	}
	if got := rec.Body.String(); got != `{"error":"boom","success":false}` {
		t.Errorf("body = %q", got)
	}
}
