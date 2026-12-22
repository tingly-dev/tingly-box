// Package credentials serves the Credentials → System and Tools pages
// (.design/credentials-section.md): one metadata-only list of every secret
// Tingly Box issues or keeps for a tool, plus an explicit, audited reveal and
// a rotate for the secrets Tingly Box itself issues. The list never carries a
// secret value; only Reveal and Rotate answer with one.
package credentials

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Kinds are the two pages.
const (
	KindSystem = "system"
	KindTools  = "tools"
)

// Status values.
const (
	StatusSet     = "set"
	StatusUnset   = "unset"
	StatusInvalid = "invalid"
)

// Credential is one row. It describes a secret without carrying it.
type Credential struct {
	// ID is opaque to the client; it is sent back to Reveal and Rotate.
	ID string `json:"id"`
	// Group is the section: access, sharing, remote, signing (system);
	// webtool, mcp, bot, github (tools).
	Group string `json:"group"`
	// Key names the kind of secret (user_token, model_token, mcp_token,
	// jwt_secret, api_token_secret, sharing_key, remote_host, webtool_key,
	// mcp_header, mcp_env, mcp_oauth_secret, bot_secret, github). The UI
	// localises names and "used by" from it.
	Key string `json:"key"`
	// Label is the user's own name for the owner (bot, host, sharing key, MCP
	// source); empty for fixed secrets.
	Label string `json:"label,omitempty"`
	// Field is the field inside the owner (env name, header name, auth field).
	Field string `json:"field,omitempty"`
	// Storage says where the secret lives, for the name tooltip.
	Storage string `json:"storage"`
	Status  string `json:"status"`
	// Hint is a short prefix…suffix of the value, or a ${VAR} reference.
	Hint string `json:"hint,omitempty"`
	// Flags lists which secrets are set when the value is never shown
	// (remote host: token, password, passphrase).
	Flags      []string   `json:"flags,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Revealable bool       `json:"revealable"`
	Rotatable  bool       `json:"rotatable"`
	// Ref identifies the owner for the feature's own edit form: a bot uuid,
	// remote host id or MCP source id.
	Ref string `json:"ref,omitempty"`
	// Platform is the bot platform for bot secrets.
	Platform string `json:"platform,omitempty"`
}

// ListQuery selects a page.
type ListQuery struct {
	Kind string `form:"kind" json:"kind" binding:"required" description:"system or tools"`
}

// ListResponse is the list.
type ListResponse struct {
	Success bool         `json:"success"`
	Data    []Credential `json:"data"`
}

// SecretRequest names one credential.
type SecretRequest struct {
	ID string `json:"id" binding:"required"`
}

// SecretResponse carries a value: the stored one (Reveal) or the new one
// (Rotate).
type SecretResponse struct {
	Success bool   `json:"success"`
	ID      string `json:"id"`
	Value   string `json:"value"`
}

// AuditFunc records a reveal or rotation.
type AuditFunc func(action string, details map[string]any, success bool, message string)

// Deps are the stores the handler reads. Any may be nil; its rows are skipped.
type Deps struct {
	Config      *config.Config
	APITokens   *db.APITokenStore
	BotSettings *db.ImBotSettingsStore
	// RemoteHosts returns the manager when remote hosts are available.
	RemoteHosts func() *remotehost.Manager
	// GitHubSignedIn reports whether `gh` has a login (Projects uses it).
	GitHubSignedIn func() bool
	Audit          AuditFunc
}

// Handler serves /credentials.
type Handler struct {
	deps Deps
}

var _ module.Module = (*Handler)(nil)

// NewHandler builds the handler. A nil Audit logs through logrus.
func NewHandler(deps Deps) *Handler {
	if deps.Audit == nil {
		deps.Audit = func(action string, details map[string]any, success bool, message string) {
			logrus.WithFields(logrus.Fields{"action": action, "details": details, "success": success}).Info(message)
		}
	}
	return &Handler{deps: deps}
}

// RegisterRoutes mounts the routes behind user authentication, the same group
// as Access control.
func (h *Handler) RegisterRoutes(rt *module.Routes) {
	g := rt.V1
	g.GET("/credentials", h.List,
		swagger.WithTags("credentials"),
		swagger.WithDescription("List system or tool credentials. Never returns secret values."),
		swagger.WithQueryModel(ListQuery{}),
		swagger.WithResponseModel(ListResponse{}),
	)
	g.POST("/credentials/reveal", h.Reveal,
		swagger.WithTags("credentials"),
		swagger.WithDescription("Return one credential's value. Every call is written to the audit log."),
		swagger.WithRequestModel(SecretRequest{}),
		swagger.WithResponseModel(SecretResponse{}),
	)
	g.POST("/credentials/rotate", h.Rotate,
		swagger.WithTags("credentials"),
		swagger.WithDescription("Replace a Tingly Box-issued token with a new random one and return it once. Audited."),
		swagger.WithRequestModel(SecretRequest{}),
		swagger.WithResponseModel(SecretResponse{}),
	)
}

// List handles GET /credentials?kind=system|tools.
func (h *Handler) List(c *gin.Context) {
	var q ListQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		apierr.Send(c, http.StatusBadRequest, errors.New("kind is required"), "invalid_request_error")
		return
	}
	var rows []Credential
	switch q.Kind {
	case KindSystem:
		rows = h.systemRows()
	case KindTools:
		rows = h.toolRows()
	default:
		apierr.Send(c, http.StatusBadRequest, errors.New("kind must be system or tools"), "invalid_request_error")
		return
	}
	if rows == nil {
		rows = []Credential{}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, ListResponse{Success: true, Data: rows})
}

// Reveal handles POST /credentials/reveal.
func (h *Handler) Reveal(c *gin.Context) {
	var req SecretRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Send(c, http.StatusBadRequest, errors.New("id is required"), "invalid_request_error")
		return
	}
	value, err := h.reveal(req.ID)
	h.audit(c, "credential_reveal", req.ID, err)
	if err != nil {
		sendErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, SecretResponse{Success: true, ID: req.ID, Value: value})
}

// Rotate handles POST /credentials/rotate.
func (h *Handler) Rotate(c *gin.Context) {
	var req SecretRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Send(c, http.StatusBadRequest, errors.New("id is required"), "invalid_request_error")
		return
	}
	value, err := h.rotate(req.ID)
	h.audit(c, "credential_rotate", req.ID, err)
	if err != nil {
		sendErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, SecretResponse{Success: true, ID: req.ID, Value: value})
}

func (h *Handler) audit(c *gin.Context, action, id string, err error) {
	details := map[string]any{
		"credential": id,
		"client_ip":  c.ClientIP(),
		"user_agent": c.Request.UserAgent(),
	}
	msg := action + " " + id
	if err != nil {
		details["error"] = err.Error()
		msg += " refused"
	}
	h.deps.Audit(action, details, err == nil, msg)
}

var (
	errNotFound      = errors.New("credential not found")
	errNotRevealable = errors.New("this credential cannot be revealed")
	errNotRotatable  = errors.New("this credential cannot be rotated here")
	errUnavailable   = errors.New("the store for this credential is unavailable")
)

func sendErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errNotFound):
		apierr.Send(c, http.StatusNotFound, err, "not_found_error")
	case errors.Is(err, errNotRevealable), errors.Is(err, errNotRotatable):
		apierr.Send(c, http.StatusBadRequest, err, "invalid_request_error")
	case errors.Is(err, errUnavailable):
		apierr.Send(c, http.StatusServiceUnavailable, err, "unavailable_error")
	default:
		apierr.Send(c, http.StatusInternalServerError, err, "internal_error")
	}
}

// hint shows a value's shape without enough of it to use: the known prefix
// (tb-user-, tb-share-, …) or its first three characters, then the last four.
// Short values get no hint.
func hint(v string) string {
	v = strings.TrimSpace(v)
	if len(v) < 12 {
		return ""
	}
	prefix := v[:3]
	if i := strings.LastIndex(v[:min(len(v)-8, 10)], "-"); i > 0 {
		prefix = v[:i+1]
	}
	return prefix + "…" + v[len(v)-4:]
}
