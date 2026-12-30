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

// Render is what linked pages need to draw a page (pages.go): a Chrome binary
// and the address of a page that mounts the editor with features.headless.
// Either one empty leaves linked pages off.
type Render struct {
	Chrome string
	Editor string
}

// New serves the projects under root. agent runs the editor's built-in agent
// (see Agent); nil leaves it off. render turns on linked pages.
func New(root string, token func() string, agent sdk.AgentRunner, render Render) (*Workspace, error) {
	h := &Workspace{key: rand.Text(), userToken: token}
	// Git is what the editor's Commit and Stages run. The module decides
	// which repository a project may use and keeps hooks off.
	opts := sdk.Options{ProjectsDir: root, BasePath: Prefix, Agent: agent, Git: sdk.CommandGit()}
	if render.Chrome != "" && render.Editor != "" {
		opts.Pages = &Pages{chrome: render.Chrome, editor: render.Editor, w: h, slots: make(chan struct{}, 1)}
	}
	handler, err := sdk.NewHandler(opts)
	if err != nil {
		return nil, err
	}
	h.handler = handler
	return h, nil
}
func (h *Workspace) Close() error { return h.handler.Close() }

// mint is a fresh session cookie for the current admin token.
func (h *Workspace) mint(secure bool) *http.Cookie {
	expires := strconv.FormatInt(time.Now().Add(lifetime).Unix(), 10)
	return &http.Cookie{Name: sessionName, Value: expires + "." + h.sign(expires, h.userToken()), Path: Prefix + "/api/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds())}
}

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
		http.SetCookie(w, h.mint(r.TLS != nil))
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
