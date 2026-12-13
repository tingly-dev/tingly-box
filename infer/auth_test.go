package infer

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkerAuthentication(t *testing.T) {
	h := RequireBearer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), "local")
	for _, tc := range []struct {
		values []string
		code   int
	}{
		{nil, 401}, {[]string{"Bearer bad"}, 401}, {[]string{"Bearer local", "Bearer bad"}, 401}, {[]string{"Bearer local"}, 204},
	} {
		req := httptest.NewRequest("GET", "/healthz", nil)
		req.Header["Authorization"] = tc.values
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatal(w.Code)
		}
	}
}
