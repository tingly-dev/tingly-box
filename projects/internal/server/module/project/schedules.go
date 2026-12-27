package project

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
	"github.com/tingly-dev/tingly-box/projects/internal/remoteclass"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// ScheduleListResponse lists a project's scheduled prompts.
type ScheduleListResponse struct {
	Schedules []db.Schedule `json:"schedules"`
}

// CreateScheduleRequest configures a new scheduled prompt.
type CreateScheduleRequest struct {
	// Prompt is the message sent to the coordinator.
	Prompt string `json:"prompt" binding:"required"`
	// Cron is a standard 5-field expression, evaluated in Timezone.
	Cron string `json:"cron" binding:"required"`
	// Timezone is an IANA zone and is required. The settings UI sends the
	// browser's zone; the server never infers one.
	Timezone string `json:"timezone" binding:"required"`
	// Enabled defaults to true.
	Enabled *bool `json:"enabled,omitempty"`
}

// UpdateScheduleRequest changes the fields that are set.
type UpdateScheduleRequest struct {
	// Version is the version the editor read; a stale one is a 409 and the
	// caller reloads. Omitted falls back to the version just read.
	Version  *int    `json:"version,omitempty"`
	Prompt   *string `json:"prompt,omitempty"`
	Cron     *string `json:"cron,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
	Enabled  *bool   `json:"enabled,omitempty"`
}

// PreviewScheduleRequest asks for the next run times of an expression.
type PreviewScheduleRequest struct {
	Cron     string `json:"cron" binding:"required"`
	Timezone string `json:"timezone,omitempty"`
}

// PreviewScheduleResponse is the preview: the next runs, or why it is invalid.
type PreviewScheduleResponse struct {
	NextRuns []time.Time `json:"next_runs"`
	Error    string      `json:"error,omitempty"`
}

func (h *Handler) registerScheduleRoutes(api *swagger.RouteGroup, tag func(*swagger.RouteConfig)) {
	api.GET("/projects/:id/schedules", h.listSchedules, tag,
		swagger.WithDescription("List a project's scheduled prompts with their next and last run"),
		swagger.WithResponseModel(ScheduleListResponse{}),
		remoteclass.With(remoteclass.Rewrite))
	api.POST("/projects/:id/schedules", h.createSchedule, tag,
		swagger.WithDescription("Add a scheduled prompt: at the times the cron expression names (in its timezone), the prompt is sent to the project's coordinator as a user message"),
		swagger.WithRequestModel(CreateScheduleRequest{}),
		swagger.WithResponseModel(db.Schedule{}),
		remoteclass.With(remoteclass.Rewrite))
	api.POST("/projects/:id/schedules/preview", h.previewSchedule, tag,
		swagger.WithDescription("Check a cron expression and list its next runs in its timezone; an invalid expression answers with error and no runs"),
		swagger.WithRequestModel(PreviewScheduleRequest{}),
		swagger.WithResponseModel(PreviewScheduleResponse{}),
		remoteclass.With(remoteclass.Rewrite))
	api.PATCH("/projects/:id/schedules/:scheduleId", h.updateSchedule, tag,
		swagger.WithDescription("Change a scheduled prompt, its schedule, timezone or enabled switch; the next run is recomputed"),
		swagger.WithRequestModel(UpdateScheduleRequest{}),
		swagger.WithResponseModel(db.Schedule{}),
		remoteclass.With(remoteclass.Rewrite))
	api.POST("/projects/:id/schedules/:scheduleId/run", h.runSchedule, tag,
		swagger.WithDescription("Run a scheduled prompt once now, as a scheduled run does: its prompt goes to the coordinator and the result is its last run. Its next run, switch and cron stay as they are; 409 while it is already running"),
		swagger.WithResponseModel(db.Schedule{}),
		remoteclass.With(remoteclass.Rewrite))
	api.DELETE("/projects/:id/schedules/:scheduleId", h.deleteSchedule, tag,
		swagger.WithDescription("Delete a scheduled prompt"),
		swagger.WithResponseModel(OKResponse{}),
		remoteclass.With(remoteclass.Rewrite))
}

// scheduleProject loads the project and refuses a folder: only a project has a
// coordinator to send a prompt to.
func (h *Handler) scheduleProject(c *gin.Context) (*db.Project, bool) {
	p, ok := h.project(c)
	if !ok {
		return nil, false
	}
	if p.Type == db.ProjectFolder {
		apierr.BadRequest(c, "a folder has no coordinator; schedules belong to a project")
		return nil, false
	}
	return p, true
}

func (h *Handler) listSchedules(c *gin.Context) {
	p, ok := h.scheduleProject(c)
	if !ok {
		return
	}
	list, err := h.svc.Store.ListSchedules(p.ID)
	if err != nil {
		apierr.Store(c, err, "schedules")
		return
	}
	c.JSON(http.StatusOK, ScheduleListResponse{Schedules: list})
}

func (h *Handler) createSchedule(c *gin.Context) {
	var req CreateScheduleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	p, ok := h.scheduleProject(c)
	if !ok {
		return
	}
	tz, next, err := rt.ValidateScheduleWrite(req.Prompt, req.Cron, req.Timezone, time.Now())
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	sc := &db.Schedule{
		ProjectID: p.ID,
		Prompt:    strings.TrimSpace(req.Prompt),
		Cron:      strings.TrimSpace(req.Cron),
		Timezone:  tz,
		Enabled:   enabled,
		NextRunAt: &next,
		CreatedBy: "web",
		UpdatedBy: "web",
	}
	if err := h.svc.Store.CreateSchedule(sc, rt.MaxSchedulesPerProject); err != nil {
		if errors.Is(err, db.ErrScheduleLimit) {
			apierr.BadRequest(c, "too many schedules in this project (max 50)")
			return
		}
		apierr.Store(c, err, "schedule")
		return
	}
	c.JSON(http.StatusCreated, sc)
}

func (h *Handler) updateSchedule(c *gin.Context) {
	var req UpdateScheduleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	p, ok := h.scheduleProject(c)
	if !ok {
		return
	}
	sc, err := h.svc.Store.GetSchedule(p.ID, c.Param("scheduleId"))
	if err != nil {
		apierr.Store(c, err, "schedule")
		return
	}
	prompt, expr, tz := sc.Prompt, sc.Cron, sc.Timezone
	if req.Prompt != nil {
		prompt = *req.Prompt
	}
	if req.Cron != nil {
		expr = *req.Cron
	}
	if req.Timezone != nil {
		tz = *req.Timezone
	}
	tz, next, err := rt.ValidateScheduleWrite(prompt, expr, tz, time.Now())
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	expected := sc.Version
	if req.Version != nil {
		if *req.Version <= 0 {
			apierr.BadRequest(c, "version must be a positive number")
			return
		}
		expected = *req.Version
	}
	if expected != sc.Version {
		apierr.Message(c, http.StatusConflict, "the schedule changed since you loaded it; reload and try again")
		return
	}
	sc.Prompt = strings.TrimSpace(prompt)
	sc.Cron = strings.TrimSpace(expr)
	sc.Timezone = tz
	sc.NextRunAt = &next
	if req.Enabled != nil {
		sc.Enabled = *req.Enabled
	}
	sc.UpdatedBy = "web"
	if err := h.svc.Store.UpdateSchedule(sc, expected); err != nil {
		if errors.Is(err, db.ErrVersionConflict) {
			apierr.Message(c, http.StatusConflict, "the schedule changed since you loaded it; reload and try again")
			return
		}
		apierr.Store(c, err, "schedule")
		return
	}
	updated, err := h.svc.Store.GetSchedule(p.ID, sc.ID)
	if err != nil {
		apierr.Store(c, err, "schedule")
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *Handler) deleteSchedule(c *gin.Context) {
	p, ok := h.scheduleProject(c)
	if !ok {
		return
	}
	if err := h.svc.Store.DeleteSchedule(p.ID, c.Param("scheduleId")); err != nil {
		apierr.Store(c, err, "schedule")
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) runSchedule(c *gin.Context) {
	p, ok := h.scheduleProject(c)
	if !ok {
		return
	}
	if h.svc.Scheduler == nil {
		apierr.Message(c, http.StatusServiceUnavailable, "schedules are not running")
		return
	}
	sc, err := h.svc.Scheduler.RunNow(p.ID, c.Param("scheduleId"))
	if err != nil {
		if errors.Is(err, rt.ErrScheduleRunning) {
			apierr.Message(c, http.StatusConflict, "this schedule is running now; wait for it to finish")
			return
		}
		apierr.Store(c, err, "schedule")
		return
	}
	c.JSON(http.StatusOK, sc)
}

func (h *Handler) previewSchedule(c *gin.Context) {
	var req PreviewScheduleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if _, ok := h.scheduleProject(c); !ok {
		return
	}
	loc, err := rt.LoadScheduleLocation(req.Timezone)
	if err != nil {
		c.JSON(http.StatusOK, PreviewScheduleResponse{NextRuns: []time.Time{}, Error: err.Error()})
		return
	}
	runs, err := rt.ScheduleNextRuns(req.Cron, loc.String(), time.Now(), 5)
	if err != nil {
		c.JSON(http.StatusOK, PreviewScheduleResponse{NextRuns: []time.Time{}, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, PreviewScheduleResponse{NextRuns: runs})
}
