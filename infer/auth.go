package infer

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

// RequireBearer protects all worker routes, including discovery and health.
// Keep the worker on loopback even when a provider credential is configured.
func RequireBearer(next http.Handler, key string) http.Handler {
	expected := sha256.Sum256([]byte("Bearer " + key))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Values("Authorization")
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if key == "" || len(auth) != 1 || subtle.ConstantTimeCompare(expected[:], got[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			respond(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"type": "authentication_error", "message": "invalid inference credential"}})
			return
		}
		next.ServeHTTP(w, r)
	})
}
