package imbot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/channel"
)

type channelTransportFacts struct{ registry *channel.Registry }

func (s channelTransportFacts) TransportFacts(botUUID string, _ access.CapabilityName, _ access.ActionName) (access.TransportStatus, bool) {
	if s.registry == nil {
		return access.TransportOffline, false
	}
	_, ok := s.registry.Get(botUUID)
	if !ok {
		return access.TransportOffline, false
	}
	return access.TransportOnline, true
}

type CapabilityUpdateRequest struct {
	Enabled bool            `json:"enabled"`
	Config  json.RawMessage `json:"config,omitempty"`
}
type CapabilityListResponse struct {
	Capabilities []access.BotCapability `json:"capabilities"`
	BotRunning   bool                   `json:"bot_running"`
}

// BotCapabilitySummary is one bot's entry in a batch capabilities response —
// the same pair the single-bot CapabilityListResponse carries, plus the UUID
// so the caller can join it back onto its bot list.
type BotCapabilitySummary struct {
	BotUUID      string                 `json:"bot_uuid"`
	Capabilities []access.BotCapability `json:"capabilities"`
	BotRunning   bool                   `json:"bot_running"`
}
type CapabilityBatchResponse struct {
	Bots []BotCapabilitySummary `json:"bots"`
}
type CapabilityUpdateResponse struct {
	Capability access.BotCapability `json:"capability"`
	BotRunning bool                 `json:"bot_running"`
	Reason     string               `json:"reason,omitempty"`
}
type BlockedUpdateRequest struct {
	Blocked *bool `json:"blocked"`
}
type PermissionUpdateRequest struct {
	Effect access.AccessEffect `json:"effect"`
}

// PermissionWrite is one explicit capability/action/effect row in a batch
// permission update.
type PermissionWrite struct {
	Capability access.CapabilityName `json:"capability"`
	Action     access.ActionName     `json:"action"`
	Effect     access.AccessEffect   `json:"effect"`
}

// PermissionsUpdateRequest carries a batch of permission rows that must be
// applied atomically.
type PermissionsUpdateRequest struct {
	Permissions []PermissionWrite `json:"permissions"`
}
type DirectChatDetailResponse struct {
	Chat        access.DirectChat   `json:"chat"`
	Permissions []access.Permission `json:"permissions"`
}
type DirectChatListResponse struct {
	Chats []DirectChatDetailResponse `json:"chats"`
}
type GroupDetailResponse struct {
	Group        access.Group                                  `json:"group"`
	Capabilities map[access.CapabilityName]access.AccessEffect `json:"capabilities"`
	Actors       []access.GroupActor                           `json:"actors"`
}
type GroupListResponse struct {
	Groups []access.Group `json:"groups"`
}
type GroupActorPutRequest struct {
	ExternalActorID string `json:"external_actor_id"`
	DisplayName     string `json:"display_name,omitempty"`
	Label           string `json:"label,omitempty"`
}
type GroupActorsResponse struct {
	Actors []access.GroupActor `json:"actors"`
}
type AuthorizeCheckRequest struct {
	ActorID    string                `json:"actor_id,omitempty"`
	Capability access.CapabilityName `json:"capability"`
	Action     access.ActionName     `json:"action"`
	RouteID    string                `json:"route_id,omitempty"`
	RequestID  string                `json:"request_id,omitempty"`
}
type AuthorizeCheckResponse struct {
	Decision access.AuthorizationDecision `json:"decision"`
}
type RouteTargetRequest struct {
	Kind access.TargetKind `json:"kind"`
	ID   string            `json:"id"`
}
type RouteWriteRequest struct {
	Name        string             `json:"name"`
	Source      string             `json:"source"`
	Events      []string           `json:"events"`
	Target      RouteTargetRequest `json:"target"`
	Enabled     bool               `json:"enabled"`
	Options     json.RawMessage    `json:"options,omitempty"`
	GrantNotify bool               `json:"grant_notify,omitempty"`
}
type RouteResponse struct {
	Route access.Route `json:"route"`
}
type RouteListResponse struct {
	Routes []access.Route `json:"routes"`
}
type OKResponse struct {
	OK bool `json:"ok"`
}

func routeFromRequest(botUUID, routeID string, req RouteWriteRequest) access.Route {
	events, _ := json.Marshal(req.Events)
	return access.Route{
		ID:          routeID,
		BotUUID:     botUUID,
		Name:        req.Name,
		Source:      req.Source,
		EventFilter: events,
		Target:      access.TargetRef{Kind: req.Target.Kind, ID: req.Target.ID},
		Enabled:     req.Enabled,
		Options:     req.Options,
	}
}

func (h *Handler) requireAccess(c *gin.Context) bool {
	if h.accessStore == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "bot access store not available")
		return false
	}
	return true
}
func accessError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, db.ErrAccessTargetNotFound):
		apierr.Message(c, http.StatusNotFound, "target not found")
	case errors.Is(err, db.ErrInvalidCapability), errors.Is(err, db.ErrInvalidPermission):
		apierr.Message(c, http.StatusUnprocessableEntity, err.Error())
	case strings.HasPrefix(err.Error(), "target_has_routes"):
		c.JSON(http.StatusConflict, gin.H{"error": "target_has_routes", "details": err.Error()})
	default:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
	}
}

func (h *Handler) ListCapabilities(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	caps, err := h.accessStore.ListCapabilities(c.Request.Context(), c.Param("bot"))
	if err != nil {
		accessError(c, err)
		return
	}
	running := h.botMgr != nil && h.botMgr.IsRunning(c.Param("bot"))
	c.JSON(http.StatusOK, CapabilityListResponse{Capabilities: caps, BotRunning: running})
}

// maxBatchCapabilityBots bounds the batch read so a query string cannot turn
// into an unbounded SQL IN list. The bots pages ask for every configured bot,
// which is far below this.
const maxBatchCapabilityBots = 200

// parseBotUUIDs splits the comma-separated `bots` query parameter, dropping
// blanks and duplicates while preserving request order.
func parseBotUUIDs(raw string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 8)
	for _, part := range strings.Split(raw, ",") {
		uuid := strings.TrimSpace(part)
		if uuid == "" {
			continue
		}
		if _, ok := seen[uuid]; ok {
			continue
		}
		seen[uuid] = struct{}{}
		out = append(out, uuid)
	}
	return out
}

// ListCapabilitiesBatch returns the capabilities of several bots in one
// request (GET /bots/capabilities?bots=uuid1,uuid2). List pages use this
// instead of one ListCapabilities call per bot. Unknown UUIDs come back with
// an empty list, mirroring ListCapabilities' behavior.
func (h *Handler) ListCapabilitiesBatch(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	uuids := parseBotUUIDs(c.Query("bots"))
	if len(uuids) == 0 {
		apierr.Message(c, http.StatusUnprocessableEntity, "bots query parameter is required")
		return
	}
	if len(uuids) > maxBatchCapabilityBots {
		apierr.Message(c, http.StatusUnprocessableEntity, "too many bots; request at most 200 at a time")
		return
	}
	capsByBot, err := h.accessStore.ListCapabilitiesForBots(c.Request.Context(), uuids)
	if err != nil {
		accessError(c, err)
		return
	}
	bots := make([]BotCapabilitySummary, 0, len(uuids))
	for _, uuid := range uuids {
		caps := capsByBot[uuid]
		if caps == nil {
			caps = []access.BotCapability{}
		}
		bots = append(bots, BotCapabilitySummary{
			BotUUID:      uuid,
			Capabilities: caps,
			BotRunning:   h.botMgr != nil && h.botMgr.IsRunning(uuid),
		})
	}
	c.JSON(http.StatusOK, CapabilityBatchResponse{Bots: bots})
}
func (h *Handler) PutCapability(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	name := access.CapabilityName(c.Param("capability"))
	if !name.Valid() {
		apierr.Message(c, http.StatusUnprocessableEntity, "unknown capability")
		return
	}
	var req CapabilityUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body")
		return
	}
	capability := access.BotCapability{BotUUID: c.Param("bot"), Name: name, Enabled: req.Enabled, Config: req.Config}
	botSettings, err := h.store.GetSettingsByUUID(capability.BotUUID)
	if err != nil || botSettings.UUID == "" {
		apierr.Message(c, http.StatusNotFound, "bot not found")
		return
	}
	if err := h.accessStore.PutCapability(c.Request.Context(), capability); err != nil {
		accessError(c, err)
		return
	}
	enabled, err := h.accessStore.AnyCapabilityEnabled(c.Request.Context(), capability.BotUUID)
	if err != nil {
		accessError(c, err)
		return
	}
	// Capability changes and the Bot lifecycle gate form one operational
	// action: enabling any capability starts a stopped Bot; disabling the last
	// capability turns the now-unused Bot off. When another capability remains,
	// preserve the Bot gate so disabling Notify cannot wake or stop Remote (and
	// vice versa).
	desiredBotEnabled := botSettings.Enabled
	if req.Enabled {
		desiredBotEnabled = true
	} else if !enabled {
		desiredBotEnabled = false
	}
	if desiredBotEnabled != botSettings.Enabled {
		if err := h.store.SetEnabled(capability.BotUUID, desiredBotEnabled); err != nil {
			accessError(c, err)
			return
		}
	}
	shouldRun := desiredBotEnabled && enabled
	if h.botMgr != nil {
		if shouldRun && !h.botMgr.IsRunning(capability.BotUUID) {
			_ = h.botMgr.StartBot(context.Background(), capability.BotUUID)
		} else if shouldRun {
			// Already running for the other capability: its consumers were
			// attached at start, so restart it with the new set — otherwise
			// turning Remote Control on leaves chats with no handler.
			if err := h.botMgr.RemountBot(context.Background(), capability.BotUUID); err != nil {
				logrus.WithError(err).WithField("uuid", capability.BotUUID).Warn("Failed to remount bot after capability change")
			}
		} else if !shouldRun && h.botMgr.IsRunning(capability.BotUUID) {
			_ = h.botMgr.StopBot(capability.BotUUID)
		}
	}
	stored, _, _ := h.accessStore.GetCapability(c.Request.Context(), capability.BotUUID, name)
	reason := ""
	if !enabled {
		reason = "no_enabled_capability"
	}
	c.JSON(http.StatusOK, CapabilityUpdateResponse{Capability: stored, BotRunning: h.botMgr != nil && h.botMgr.IsRunning(capability.BotUUID), Reason: reason})
}

func (h *Handler) ListDirectChats(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	chats, err := h.accessStore.ListDirectChats(c.Request.Context(), c.Param("bot"))
	if err != nil {
		accessError(c, err)
		return
	}
	out := make([]DirectChatDetailResponse, 0, len(chats))
	for _, chat := range chats {
		p, err := h.accessStore.ListDirectChatPermissions(c.Request.Context(), c.Param("bot"), chat.ID)
		if err != nil {
			accessError(c, err)
			return
		}
		out = append(out, DirectChatDetailResponse{Chat: chat, Permissions: p})
	}
	c.JSON(http.StatusOK, DirectChatListResponse{Chats: out})
}
func (h *Handler) GetDirectChat(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	chat, ok, err := h.accessStore.GetDirectChat(c.Request.Context(), c.Param("bot"), c.Param("chat"))
	if err != nil {
		accessError(c, err)
		return
	}
	if !ok {
		apierr.Message(c, http.StatusNotFound, "chat not found")
		return
	}
	p, err := h.accessStore.ListDirectChatPermissions(c.Request.Context(), c.Param("bot"), chat.ID)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, DirectChatDetailResponse{Chat: chat, Permissions: p})
}
func (h *Handler) PutDirectChatBlocked(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req BlockedUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Blocked == nil {
		apierr.Message(c, http.StatusBadRequest, "blocked is required")
		return
	}
	if err := h.accessStore.SetDirectChatBlocked(c.Request.Context(), c.Param("bot"), c.Param("chat"), *req.Blocked); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

// PutDirectChatPermissions applies a batch of explicit Direct Chat permission
// rows in one store transaction, so a preset can never half-apply.
func (h *Handler) PutDirectChatPermissions(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req PermissionsUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Permissions) == 0 {
		apierr.Message(c, http.StatusBadRequest, "permissions is required")
		return
	}
	perms := make([]access.Permission, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		perms = append(perms, access.Permission{Capability: p.Capability, Action: p.Action, Effect: p.Effect})
	}
	if err := h.accessStore.SetDirectChatPermissions(c.Request.Context(), c.Param("bot"), c.Param("chat"), perms); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) PutDirectChatPermission(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req PermissionUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.accessStore.SetDirectChatPermission(c.Request.Context(), c.Param("bot"), c.Param("chat"), access.CapabilityName(c.Param("capability")), access.ActionName(c.Param("action")), req.Effect); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) UnpairDirectChat(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	if err := h.accessStore.UnpairDirectChat(c.Request.Context(), c.Param("bot"), c.Param("chat")); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) DeleteDirectChat(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	if err := h.accessStore.DeleteDirectChat(c.Request.Context(), c.Param("bot"), c.Param("chat")); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) ListGroups(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	groups, err := h.accessStore.ListGroups(c.Request.Context(), c.Param("bot"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, GroupListResponse{Groups: groups})
}
func (h *Handler) GetGroup(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	group, ok, err := h.accessStore.GetGroup(c.Request.Context(), c.Param("bot"), c.Param("group"))
	if err != nil {
		accessError(c, err)
		return
	}
	if !ok {
		apierr.Message(c, http.StatusNotFound, "group not found")
		return
	}
	caps, err := h.accessStore.ListGroupCapabilities(c.Request.Context(), c.Param("bot"), group.ID)
	if err != nil {
		accessError(c, err)
		return
	}
	actors, err := h.accessStore.ListGroupActors(c.Request.Context(), c.Param("bot"), group.ID)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, GroupDetailResponse{Group: group, Capabilities: caps, Actors: actors})
}
func (h *Handler) PutGroupBlocked(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req BlockedUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Blocked == nil {
		apierr.Message(c, http.StatusBadRequest, "blocked is required")
		return
	}
	if err := h.accessStore.SetGroupBlocked(c.Request.Context(), c.Param("bot"), c.Param("group"), *req.Blocked); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) PutGroupCapability(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req PermissionUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.accessStore.SetGroupCapability(c.Request.Context(), c.Param("bot"), c.Param("group"), access.CapabilityName(c.Param("capability")), req.Effect); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) DeleteGroup(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	if err := h.accessStore.DeleteGroup(c.Request.Context(), c.Param("bot"), c.Param("group")); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) ListGroupActors(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	actors, err := h.accessStore.ListGroupActors(c.Request.Context(), c.Param("bot"), c.Param("group"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, GroupActorsResponse{Actors: actors})
}
func (h *Handler) PutGroupActor(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req GroupActorPutRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ExternalActorID == "" {
		apierr.Message(c, http.StatusBadRequest, "external_actor_id is required")
		return
	}
	actor, err := h.accessStore.AddGroupActor(c.Request.Context(), c.Param("bot"), c.Param("group"), req.ExternalActorID, req.DisplayName, req.Label)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, actor)
}
func (h *Handler) PutGroupActorPermission(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req PermissionUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.accessStore.SetGroupActorPermission(c.Request.Context(), c.Param("bot"), c.Param("group"), c.Param("actor"), access.CapabilityName(c.Param("capability")), access.ActionName(c.Param("action")), req.Effect); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) DeleteGroupActor(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	if err := h.accessStore.RemoveGroupActor(c.Request.Context(), c.Param("bot"), c.Param("group"), c.Param("actor")); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) authorizeCheck(c *gin.Context, target access.TargetRef) {
	if h.authorizer == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "authorizer unavailable")
		return
	}
	var req AuthorizeCheckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Message(c, http.StatusBadRequest, "invalid request body")
		return
	}
	decision := h.authorizer.Evaluate(c.Request.Context(), access.AuthorizationRequest{BotUUID: c.Param("bot"), Target: target, ActorID: req.ActorID, Capability: req.Capability, Action: req.Action, RouteID: req.RouteID, RequestID: req.RequestID})
	c.JSON(http.StatusOK, AuthorizeCheckResponse{Decision: decision})
}
func (h *Handler) AuthorizeDirectChat(c *gin.Context) {
	h.authorizeCheck(c, access.TargetRef{Kind: access.TargetDirectChat, ID: c.Param("chat")})
}
func (h *Handler) AuthorizeGroup(c *gin.Context) {
	h.authorizeCheck(c, access.TargetRef{Kind: access.TargetGroup, ID: c.Param("group")})
}

func (h *Handler) ListRoutes(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	routes, err := h.accessStore.ListRoutes(c.Request.Context(), c.Param("bot"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, RouteListResponse{Routes: routes})
}
func (h *Handler) GetRoute(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	route, ok, err := h.accessStore.GetRoute(c.Request.Context(), c.Param("bot"), c.Param("route"))
	if err != nil {
		accessError(c, err)
		return
	}
	if !ok {
		apierr.Message(c, http.StatusNotFound, "route not found")
		return
	}
	c.JSON(http.StatusOK, RouteResponse{Route: route})
}
func (h *Handler) CreateRoute(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req RouteWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Name == "" || req.Source == "" || req.Target.ID == "" {
		apierr.Message(c, http.StatusBadRequest, "name, source and target are required")
		return
	}
	route, err := h.accessStore.CreateRoute(c.Request.Context(), routeFromRequest(c.Param("bot"), "", req), req.GrantNotify)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusCreated, RouteResponse{Route: route})
}
func (h *Handler) UpdateRoute(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	var req RouteWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Name == "" || req.Source == "" || req.Target.ID == "" {
		apierr.Message(c, http.StatusBadRequest, "name, source and target are required")
		return
	}
	route, err := h.accessStore.UpdateRoute(c.Request.Context(), routeFromRequest(c.Param("bot"), c.Param("route"), req), req.GrantNotify)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, RouteResponse{Route: route})
}
func (h *Handler) DeleteRoute(c *gin.Context) {
	if !h.requireAccess(c) {
		return
	}
	if err := h.accessStore.DeleteRoute(c.Request.Context(), c.Param("bot"), c.Param("route")); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

type AliasUpdateRequest struct {
	Alias *string `json:"alias"`
}

func (h *Handler) putTargetAlias(c *gin.Context, kind, param string) {
	if !h.requireAccess(c) {
		return
	}
	var req AliasUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Alias == nil {
		apierr.Message(c, http.StatusBadRequest, "alias is required")
		return
	}
	if err := h.accessStore.SetTargetAlias(c.Request.Context(), c.Param("bot"), c.Param(param), kind, *req.Alias); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
func (h *Handler) PutDirectChatAlias(c *gin.Context) { h.putTargetAlias(c, "chat", "chat") }
func (h *Handler) PutGroupAlias(c *gin.Context)      { h.putTargetAlias(c, "group", "group") }

// ========== Group invite codes ==========
//
// A group invite is the self-service half of adding a GroupActor: the operator
// mints a code for one group, and a member sends /bind CODE in that group to
// be added with the default permissions (start + approve; privileged still
// denied). Codes live in memory, are single-use and expire, so the Web exposes
// reveal, rotate (mint again) and revoke. They are separate from the DM TOFU
// pairing code, which binds a whole DirectChat.

type GroupInviteResponse struct {
	Active bool             `json:"active"`
	Invite *bot.GroupInvite `json:"invite,omitempty"`
}

// requireGroup resolves :bot and :group and rejects a group that does not
// belong to the bot, so an invite can never be minted for another bot's group.
func (h *Handler) requireGroup(c *gin.Context) (botUUID, groupID string, ok bool) {
	if !h.requireAccess(c) {
		return "", "", false
	}
	botUUID, groupID = c.Param("bot"), c.Param("group")
	group, found, err := h.accessStore.GetGroup(c.Request.Context(), botUUID, groupID)
	if err != nil {
		accessError(c, err)
		return "", "", false
	}
	if !found {
		apierr.Message(c, http.StatusNotFound, "group not found")
		return "", "", false
	}
	return botUUID, group.ID, true
}

func (h *Handler) groupInviteManager(c *gin.Context) (*bot.GroupInviteManager, bool) {
	if h.botMgr == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "bot manager unavailable")
		return nil, false
	}
	mgr := h.botMgr.GroupInviteManager()
	if mgr == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "group invite manager unavailable")
		return nil, false
	}
	return mgr, true
}

// GetGroupInvite reveals the group's active code. Every reveal is audited,
// like the pairing-code reveal; the code is cleartext in memory by design.
func (h *Handler) GetGroupInvite(c *gin.Context) {
	botUUID, groupID, ok := h.requireGroup(c)
	if !ok {
		return
	}
	mgr, ok := h.groupInviteManager(c)
	if !ok {
		return
	}
	invite, active := mgr.Current(botUUID, groupID)
	if !active {
		c.JSON(http.StatusOK, GroupInviteResponse{Active: false})
		return
	}
	logrus.WithFields(logrus.Fields{
		"action":    "imbot.group.invite.reveal",
		"user_id":   c.GetString(constant.CtxKeyUserID),
		"client_ip": c.ClientIP(),
		"bot_uuid":  botUUID,
		"group_id":  groupID,
		"invite_id": invite.ID,
		"by":        "web",
	}).Info("group invite code revealed via web UI")
	c.JSON(http.StatusOK, GroupInviteResponse{Active: true, Invite: &invite})
}

// MintGroupInvite creates a fresh code for the group, replacing any previous
// one. The Web's "Rotate" calls it again.
func (h *Handler) MintGroupInvite(c *gin.Context) {
	botUUID, groupID, ok := h.requireGroup(c)
	if !ok {
		return
	}
	mgr, ok := h.groupInviteManager(c)
	if !ok {
		return
	}
	invite, err := mgr.Mint(botUUID, groupID, c.GetString(constant.CtxKeyUserID))
	if err != nil {
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	logrus.WithFields(logrus.Fields{
		"action":     "imbot.group.invite.mint",
		"user_id":    c.GetString(constant.CtxKeyUserID),
		"client_ip":  c.ClientIP(),
		"bot_uuid":   botUUID,
		"group_id":   groupID,
		"invite_id":  invite.ID,
		"expires_at": invite.ExpiresAt.Format(time.RFC3339),
		"by":         "web",
	}).Info("group invite code minted via web UI")
	c.JSON(http.StatusOK, GroupInviteResponse{Active: true, Invite: &invite})
}

// RevokeGroupInvite discards the group's active code. Idempotent: revoking
// when there is none still succeeds.
func (h *Handler) RevokeGroupInvite(c *gin.Context) {
	botUUID, groupID, ok := h.requireGroup(c)
	if !ok {
		return
	}
	mgr, ok := h.groupInviteManager(c)
	if !ok {
		return
	}
	mgr.Revoke(botUUID, groupID)
	logrus.WithFields(logrus.Fields{
		"action":    "imbot.group.invite.revoke",
		"user_id":   c.GetString(constant.CtxKeyUserID),
		"client_ip": c.ClientIP(),
		"bot_uuid":  botUUID,
		"group_id":  groupID,
		"by":        "web",
	}).Info("group invite code revoked via web UI")
	c.JSON(http.StatusOK, OKResponse{OK: true})
}
