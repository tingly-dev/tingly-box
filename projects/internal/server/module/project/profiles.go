package project

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
	"github.com/tingly-dev/tingly-box/projects/internal/remoteclass"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// The profile API: what the launch pickers and the quota views read, served
// by the host's ProfileSource. A host without one offers no profiles, so the
// pages read the same routes standalone and embedded, and a remote host's
// answers reach them through Tingly Box's gateway.

// LaunchProfilesResponse lists the launch profiles the host offers.
type LaunchProfilesResponse struct {
	Profiles []rt.LaunchProfile `json:"profiles"`
}

func (h *Handler) registerProfileRoutes(api *swagger.RouteGroup, tag func(*swagger.RouteConfig)) {
	// Plain for a host's gateway: a remote project's launch picker and quota
	// views read that host's profiles, whose ids are names on that machine,
	// not entities.
	api.GET("/projects/profiles", h.launchProfiles, tag,
		swagger.WithDescription("The launch profiles a coordinator, thread or folder session can run with; empty when the host has none"),
		swagger.WithResponseModel(LaunchProfilesResponse{}),
		remoteclass.With(remoteclass.Plain))
	api.GET("/projects/profiles/models", h.profileModels, tag,
		swagger.WithDescription("The model tiers a session can ask for under the host's default routing or a profile, each with where it is routed"),
		swagger.WithQuery("profile", "string", "Launch profile id; empty is the host's default routing"),
		swagger.WithResponseModel(rt.LaunchModels{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: 404, Message: "profile not found"}),
		remoteclass.With(remoteclass.Plain))
	api.GET("/projects/profiles/route", h.profileRoute, tag,
		swagger.WithDescription("Where a session's next request goes under a profile and tier, and the quota it draws on"),
		swagger.WithQuery("profile", "string", "Launch profile id; empty is the host's default routing"),
		swagger.WithQuery("tier", "string", "Model tier alias the session asks for; empty is the default tier"),
		swagger.WithQuery("model", "string", "Model the latest turn asked for, used when the tier cannot be read"),
		swagger.WithResponseModel(rt.LaunchRoute{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: 404, Message: "profile not found"}),
		remoteclass.With(remoteclass.Plain))
}

func (h *Handler) profiles() rt.ProfileSource {
	src, _ := h.svc.Host.(rt.ProfileSource)
	return src
}

func (h *Handler) launchProfiles(c *gin.Context) {
	resp := LaunchProfilesResponse{Profiles: []rt.LaunchProfile{}}
	if src := h.profiles(); src != nil {
		list, err := src.LaunchProfiles(c.Request.Context())
		if err != nil {
			apierr.Message(c, http.StatusInternalServerError, err.Error())
			return
		}
		if list != nil {
			resp.Profiles = list
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) profileModels(c *gin.Context) {
	out := rt.LaunchModels{Tiers: []rt.LaunchModelTier{}}
	if src := h.profiles(); src != nil {
		got, err := src.ProfileModels(c.Request.Context(), c.Query("profile"))
		if !profileAnswer(c, err) {
			return
		}
		out = got
		if out.Tiers == nil {
			out.Tiers = []rt.LaunchModelTier{}
		}
	} else if c.Query("profile") != "" {
		apierr.Message(c, http.StatusNotFound, rt.ErrProfileNotFound.Error())
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) profileRoute(c *gin.Context) {
	out := rt.LaunchRoute{Quota: []rt.LaunchQuota{}}
	if src := h.profiles(); src != nil {
		got, err := src.ProfileRoute(c.Request.Context(), c.Query("profile"), c.Query("tier"), c.Query("model"))
		if !profileAnswer(c, err) {
			return
		}
		out = got
		if out.Quota == nil {
			out.Quota = []rt.LaunchQuota{}
		}
	} else if c.Query("profile") != "" {
		apierr.Message(c, http.StatusNotFound, rt.ErrProfileNotFound.Error())
		return
	}
	c.JSON(http.StatusOK, out)
}

// profileAnswer writes err's response and reports false; nil reports true.
func profileAnswer(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, rt.ErrProfileNotFound):
		apierr.Message(c, http.StatusNotFound, err.Error())
	default:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
	}
	return false
}
