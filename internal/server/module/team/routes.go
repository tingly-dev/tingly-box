package team

import (
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/swagger"
)

var _ module.Module = (*Handler)(nil)

func (h *Handler) RegisterRoutes(rt *module.Routes) {
	group := rt.V1
	group.GET("/teams", h.List,
		swagger.WithTags("teams"),
		swagger.WithDescription("List teams"),
		swagger.WithResponseModel(ListResponse{}),
	)
	group.POST("/teams", h.Create,
		swagger.WithTags("teams"),
		swagger.WithDescription("Create a team"),
		swagger.WithRequestModel(CreateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.POST("/teams/:team_id/duplicate", h.Duplicate,
		swagger.WithTags("teams"),
		swagger.WithDescription("Duplicate a team's routing into a new team; sharing keys are not copied"),
		swagger.WithRequestModel(TeamDuplicateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.PUT("/teams/:team_id", h.Update,
		swagger.WithTags("teams"),
		swagger.WithDescription("Update a team"),
		swagger.WithRequestModel(UpdateRequest{}),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.PUT("/teams/:team_id/enable", h.Enable,
		swagger.WithTags("teams"),
		swagger.WithDescription("Enable a team and its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.PUT("/teams/:team_id/disable", h.Disable,
		swagger.WithTags("teams"),
		swagger.WithDescription("Disable a team and all of its sharing keys"),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.DELETE("/teams/:team_id", h.Delete,
		swagger.WithTags("teams"),
		swagger.WithDescription("Delete an empty, non-default team"),
	)
	group.PUT("/teams/:team_id/permissions/:permission", h.GrantPermission,
		swagger.WithTags("teams"),
		swagger.WithDescription("Grant a permission to a team account"),
		swagger.WithResponseModel(TeamInfo{}),
	)
	group.DELETE("/teams/:team_id/permissions/:permission", h.RevokePermission,
		swagger.WithTags("teams"),
		swagger.WithDescription("Revoke a permission from a team account"),
		swagger.WithResponseModel(TeamInfo{}),
	)
}
