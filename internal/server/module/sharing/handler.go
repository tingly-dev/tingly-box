// Package apitoken implements CRUD HTTP endpoints for shared API tokens.
// It is intentionally free of any internal/server import; error responses go
// through module/apierr, which exists to avoid that cycle.
package sharing

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/server/module/paginate"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// --- handler ----------------------------------------------------------------

// Handler handles API-token HTTP requests.
type Handler struct {
	store *db.APITokenStore
}

// NewHandler creates a Handler backed by the given store.
func NewHandler(store *db.APITokenStore) *Handler {
	return &Handler{store: store}
}

// --- helpers ----------------------------------------------------------------

func sendStoreError(c *gin.Context, err error) {
	status := http.StatusBadRequest
	errType := "invalid_request_error"
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "not found") {
		status = http.StatusNotFound
		errType = "not_found_error"
	} else if strings.Contains(message, "disabled") {
		status = http.StatusConflict
		errType = "conflict_error"
	}
	apierr.Send(c, status, err, errType)
}

// KeyID is how the control API names a key: its row id, not its string.
func KeyID(r *db.APITokenRecord) string { return strconv.FormatUint(uint64(r.ID), 10) }

// KeyHint shows a key's start and end, never enough to use it: the prefix up
// to the last dash in its first ten characters (or three), "…", the last four.
func KeyHint(v string) string {
	if len(v) < 12 {
		return "…" // too short to show any of it
	}
	prefix := v[:3]
	if i := strings.LastIndex(v[:min(len(v)-8, 10)], "-"); i > 0 {
		prefix = v[:i+1]
	}
	return prefix + "…" + v[len(v)-4:]
}

func recordToInfo(r *db.APITokenRecord) APITokenInfo {
	permissions := make([]string, len(r.Permissions))
	for i, permission := range r.Permissions {
		permissions[i] = string(permission)
	}
	return APITokenInfo{
		KeyID:       KeyID(r),
		Hint:        KeyHint(r.TokenID),
		UserID:      r.UserID,
		TeamID:      r.TeamID,
		DisplayName: r.DisplayName,
		Enabled:     r.Enabled,
		LastUsedAt:  r.LastUsedAt,
		CreatedAt:   r.CreatedAt,
		CreatedBy:   r.CreatedBy,
		Permissions: permissions,
	}
}

func generateRandomToken() (string, error) {
	b := make([]byte, 24) // 24 bytes → 48 hex chars
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// --- handlers ---------------------------------------------------------------

// Create handles POST /tokens — creates a new shared API token.
func (h *Handler) Create(c *gin.Context) {
	var req TokenCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Send(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}

	// Each token gets its own unique user_id for data isolation.
	userUUID := uuid.New().String()

	randomToken, err := generateRandomToken()
	if err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to generate token: "+err.Error()), "internal_error")
		return
	}
	tokenString := "tb-share-" + randomToken

	teamID := req.TeamID
	if teamID == "" {
		teamID = db.DefaultTeamID
	}
	record, err := h.store.CreateTokenForTeam(userUUID, tokenString, teamID, req.DisplayName, "admin", nil)
	if err != nil {
		sendStoreError(c, err)
		return
	}

	c.JSON(http.StatusCreated, TokenCreateResponse{
		Token:       tokenString,
		KeyID:       KeyID(record),
		UserID:      record.UserID,
		TeamID:      record.TeamID,
		DisplayName: record.DisplayName,
		CreatedAt:   record.CreatedAt,
	})
}

// List handles GET /tokens — lists tokens with optional filters.
func (h *Handler) List(c *gin.Context) {
	userUUID := c.Query("user_id")
	teamID := c.Query("team_id")

	var enabled *bool
	if s := c.Query("enabled"); s != "" {
		if b, err := strconv.ParseBool(s); err == nil {
			enabled = &b
		}
	}

	limit := paginate.Limit(c, 100, 0)
	offset := paginate.Offset(c)

	records, total, err := h.store.ListTokensForTeam(userUUID, teamID, enabled, limit, offset)
	if err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to list tokens: "+err.Error()), "internal_error")
		return
	}

	tokens := make([]APITokenInfo, len(records))
	for i := range records {
		tokens[i] = recordToInfo(&records[i])
	}
	c.JSON(http.StatusOK, TokenListResponse{Tokens: tokens, Total: total})
}

// MoveToTeam handles PUT /tokens/:token_id/team.
func (h *Handler) MoveToTeam(c *gin.Context) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}
	var req TokenMoveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Send(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	if err := h.store.MoveTokenToTeam(tokenID, req.TeamID); err != nil {
		sendStoreError(c, err)
		return
	}
	record, err := h.store.GetToken(tokenID)
	if err != nil {
		apierr.Send(c, http.StatusNotFound, err, "not_found_error")
		return
	}
	c.JSON(http.StatusOK, recordToInfo(record))
}

// Get handles GET /tokens/:token_id.
func (h *Handler) Get(c *gin.Context) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}

	record, err := h.store.GetToken(tokenID)
	if err != nil {
		apierr.Send(c, http.StatusNotFound, errors.New("token not found"), "not_found_error")
		return
	}

	c.JSON(http.StatusOK, recordToInfo(record))
}

// Delete handles DELETE /tokens/:token_id.
func (h *Handler) Delete(c *gin.Context) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}

	if err := h.store.DeleteToken(tokenID); err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to delete token: "+err.Error()), "internal_error")
		return
	}
	c.Status(http.StatusNoContent)
}

// GrantPermission handles PUT /tokens/:token_id/permissions/:permission.
func (h *Handler) GrantPermission(c *gin.Context) { h.setPermission(c, true) }

// RevokePermission handles DELETE /tokens/:token_id/permissions/:permission.
func (h *Handler) RevokePermission(c *gin.Context) { h.setPermission(c, false) }

// setPermission grants or revokes one permission on a single sharing-key
// account. Unknown permission names are rejected so a typo cannot persist.
func (h *Handler) setPermission(c *gin.Context, granted bool) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}
	permission := typ.AccountPermission(c.Param("permission"))
	record, err := h.store.SetPermission(tokenID, permission, granted)
	if err != nil {
		sendStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, recordToInfo(record))
}

// Enable handles PUT /tokens/:token_id/enable.
func (h *Handler) Enable(c *gin.Context) {
	h.setEnabled(c, true)
}

// Disable handles PUT /tokens/:token_id/disable.
func (h *Handler) Disable(c *gin.Context) {
	h.setEnabled(c, false)
}

func (h *Handler) setEnabled(c *gin.Context, enabled bool) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}

	action := "disable"
	if enabled {
		action = "enable"
	}
	if err := h.store.SetTokenEnabled(tokenID, enabled); err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to "+action+" token: "+err.Error()), "internal_error")
		return
	}
	c.Status(http.StatusNoContent)
}

// Regenerate handles POST /tokens/:token_id/regenerate — keeps the same
// token_id but issues a new token string.
func (h *Handler) Regenerate(c *gin.Context) {
	tokenID := c.Param("token_id")
	if tokenID == "" {
		apierr.Send(c, http.StatusBadRequest, errors.New("token_id is required"), "invalid_request_error")
		return
	}

	record, err := h.store.GetToken(tokenID)
	if err != nil {
		apierr.Send(c, http.StatusNotFound, errors.New("token not found"), "not_found_error")
		return
	}

	randomToken, err := generateRandomToken()
	if err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to generate token: "+err.Error()), "internal_error")
		return
	}
	newTokenString := "tb-share-" + randomToken

	if err := h.store.UpdateTokenString(tokenID, newTokenString); err != nil {
		apierr.Send(c, http.StatusInternalServerError, errors.New("failed to regenerate token: "+err.Error()), "internal_error")
		return
	}

	c.JSON(http.StatusOK, TokenCreateResponse{
		Token:       newTokenString,
		KeyID:       KeyID(record),
		UserID:      record.UserID,
		TeamID:      record.TeamID,
		DisplayName: record.DisplayName,
		CreatedAt:   record.CreatedAt,
	})
}
