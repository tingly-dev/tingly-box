// Package design hosts one trusted, single-admin Design workspace per OS user.
package design

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	sdk "github.com/tingly-dev/tingly-design/go"
)

const Prefix = "/api/v1/design"
const sessionName = "tb_design"
const lifetime = 30 * time.Minute

type Workspace struct {
	handler   *sdk.Handler
	key       string
	userToken func() string
}

// New serves the projects under root. agent runs the editor's built-in agent
// (see Agent); nil leaves it off.
func New(root string, token func() string, agent sdk.AgentRunner) (*Workspace, error) {
	handler, err := sdk.NewHandler(sdk.Options{ProjectsDir: root, BasePath: Prefix, Agent: agent})
	if err != nil {
		return nil, err
	}
	return &Workspace{handler: handler, key: rand.Text(), userToken: token}, nil
}
func (h *Workspace) Close() error { return h.handler.Close() }

// Bind the short-lived credential to this process, workspace and current admin
// token. Never send that token through EventSource queries or asset URLs.
func (h *Workspace) sign(expiry, token string) string {
	mac := hmac.New(sha256.New, []byte(h.key))
	mac.Write([]byte(expiry + ":" + token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *Workspace) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token := h.userToken()
	if token == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == Prefix+"/session" && r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		expires := strconv.FormatInt(time.Now().Add(lifetime).Unix(), 10)
		http.SetCookie(w, &http.Cookie{Name: sessionName, Value: expires + "." + h.sign(expires, token), Path: Prefix + "/api/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds())})
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
		return
	}
	cookie, err := r.Cookie(sessionName)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	expiry, sig, _ := strings.Cut(cookie.Value, ".")
	until, err := strconv.ParseInt(expiry, 10, 64)
	if err != nil || until <= time.Now().Unix() || !hmac.Equal([]byte(sig), []byte(h.sign(expiry, token))) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Cookies alone are insufficient: a sibling origin may be same-site.
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method == http.MethodDelete && r.URL.Path == Prefix+"/api/session" {
		http.SetCookie(w, &http.Cookie{Name: sessionName, Path: Prefix + "/api/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), time.Unix(until, 0))
	defer cancel()
	h.handler.ServeHTTP(w, r.WithContext(ctx))
}
