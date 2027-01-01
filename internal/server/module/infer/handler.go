// Package infer is the HTTP adapter of the Infer extension
// (.design/infer-extension.md §4.2): /api/v1/infer/... over internal/infer's
// Service, behind user auth and the `_global.infer` switch.
package infer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/swagger"
)

// Handler serves the Infer API.
type Handler struct {
	svc     *infersvc.Service
	enabled func() bool
}

// NewHandler serves svc while enabled reports true. A nil svc (schema
// generation) registers the routes; the gate keeps them unreachable.
func NewHandler(svc *infersvc.Service, enabled func() bool) *Handler {
	if enabled == nil {
		enabled = func() bool { return false }
	}
	return &Handler{svc: svc, enabled: enabled}
}

var _ module.Module = (*Handler)(nil)

// ErrorResponse is every failure: a stable code, the message and a hint.
type ErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Hint  string `json:"hint,omitempty"`
}

// HealthResponse is the page header: switch, host, install root, engine.
type HealthResponse struct {
	Enabled bool                  `json:"enabled"`
	Host    infersvc.InferHost    `json:"host"`
	Dir     string                `json:"dir"`
	Serving []string              `json:"serving"`
	Models  []infersvc.ModelState `json:"models"`
	Jobs    []infersvc.InferJob   `json:"jobs"`
}

// CatalogResponse lists the catalog with this host's fit.
type CatalogResponse struct {
	Models []infersvc.CatalogEntry `json:"models"`
}

// ModelsResponse lists the configured models.
type ModelsResponse struct {
	Models []infersvc.InferModel `json:"models"`
}

// JobsResponse lists this process's install jobs.
type JobsResponse struct {
	Jobs []infersvc.InferJob `json:"jobs"`
}

// RoutesRequest sets the scenarios routed to a model ("Use for…").
type RoutesRequest struct {
	Scenarios    []string `json:"scenarios"`
	RequestModel string   `json:"request_model,omitempty"`
	Fallback     bool     `json:"fallback,omitempty"`
}

// RoutesResponse is the scenarios now routed to the model.
type RoutesResponse struct {
	Scenarios []string `json:"scenarios"`
}

// UninstallResponse lists the files removed.
type UninstallResponse struct {
	Removed []string `json:"removed"`
}

func (h *Handler) gate(c *gin.Context) {
	if h.svc == nil || !h.enabled() {
		c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{Error: infersvc.ErrDisabled.Message, Code: infersvc.CodeDisabled, Hint: infersvc.ErrDisabled.Hint})
		return
	}
	c.Next()
}

// RegisterRoutes mounts /api/v1/infer/....
func (h *Handler) RegisterRoutes(rt *module.Routes) {
	group := rt.Manager.NewGroup("api", "v1", "")
	if rt.UserAuth != nil {
		group.Router.Use(rt.UserAuth)
	}
	group.Router.Use(h.gate)
	tag := swagger.WithTags("infer")
	group.GET("/infer/health", h.health, tag,
		swagger.WithDescription("Infer switch, this host (OS, profile, RAM, runtimes), install root, serving models and running jobs"),
		swagger.WithResponseModel(HealthResponse{}))
	group.GET("/infer/catalog", h.catalog, tag,
		swagger.WithDescription("Every pinned catalog model with size, license and RAM fit on this host; no network"),
		swagger.WithResponseModel(CatalogResponse{}))
	group.GET("/infer/catalog/:id/plan", h.plan, tag,
		swagger.WithPathParam("id", "string", "catalog model name"),
		swagger.WithDescription("What installing the catalog model downloads and needs on this host"),
		swagger.WithResponseModel(infersvc.InferPlan{}))
	group.GET("/infer/locate", h.locate, tag,
		swagger.WithQuery("model", "string", "model name: catalog name, absolute .gguf path, name under the models folder, or org/repo[:file or quant]"),
		swagger.WithQuery("engine", "string", "llama (default) or mlx"),
		swagger.WithDescription("Whether a custom model name is on this machine and which file it loads; no network"),
		swagger.WithResponseModel(infersvc.LocateResult{}))
	group.GET("/infer/models", h.models, tag,
		swagger.WithDescription("Configured local models with engine status and routed scenarios"),
		swagger.WithResponseModel(ModelsResponse{}))
	group.POST("/infer/models/:id/install", h.install, tag,
		swagger.WithPathParam("id", "string", "catalog model name"),
		swagger.WithRequestModel(infersvc.InstallRequest{}),
		swagger.WithDescription("Start (or join) the install job of a catalog model; 202 with the job"),
		swagger.WithResponseModel(infersvc.InferJob{}))
	group.POST("/infer/models/:id/doctor", h.doctor, tag,
		swagger.WithPathParam("id", "string", "local model id"),
		swagger.WithDescription("Re-verify a catalog model's files and runtime offline"),
		swagger.WithResponseModel(infersvc.DoctorReport{}))
	group.PUT("/infer/models/:id/routes", h.routes, tag,
		swagger.WithPathParam("id", "string", "local model id"),
		swagger.WithRequestModel(RoutesRequest{}),
		swagger.WithDescription("Route exactly these scenarios to the model (Use for…); refuses to replace another target unless fallback"),
		swagger.WithResponseModel(RoutesResponse{}))
	group.DELETE("/infer/models/:id", h.uninstall, tag,
		swagger.WithPathParam("id", "string", "local model id"),
		swagger.WithQuery("keep_files", "boolean", "keep the downloaded files"),
		swagger.WithDescription("Stop routing, unload and remove the model (and its files unless keep_files)"),
		swagger.WithResponseModel(UninstallResponse{}))
	group.GET("/infer/jobs", h.jobs, tag,
		swagger.WithDescription("Install jobs of this process, newest first"),
		swagger.WithResponseModel(JobsResponse{}))
	group.GET("/infer/jobs/:id", h.job, tag,
		swagger.WithPathParam("id", "string", "job id"),
		swagger.WithDescription("One install job"),
		swagger.WithResponseModel(infersvc.InferJob{}))
	group.GET("/infer/jobs/:id/events", h.events, tag,
		swagger.WithPathParam("id", "string", "job id"),
		swagger.WithQuery("after", "integer", "replay events after this seq"),
		swagger.WithDescription("text/event-stream of InferJobEvent; the last has final=true"),
		swagger.WithResponseModel(infersvc.InferJobEvent{}))
	group.DELETE("/infer/jobs/:id", h.cancel, tag,
		swagger.WithPathParam("id", "string", "job id"),
		swagger.WithDescription("Pause an install; installing again resumes from the downloaded part"),
		swagger.WithResponseModel(infersvc.InferJob{}))
	group.GET("/infer/settings", h.settings, tag,
		swagger.WithDescription("Install root, HF mirror, offline, runtime profile and max loaded models"),
		swagger.WithResponseModel(infersvc.InferSettings{}))
	group.PUT("/infer/settings", h.updateSettings, tag,
		swagger.WithRequestModel(infersvc.InferSettings{}),
		swagger.WithDescription("Save the settings; models re-resolve against them"),
		swagger.WithResponseModel(infersvc.InferSettings{}))
}

func fail(c *gin.Context, err error) {
	var e *infersvc.APIError
	if !errors.As(err, &e) {
		e = &infersvc.APIError{Code: infersvc.CodeInternal, Message: err.Error()}
	}
	status := http.StatusInternalServerError
	switch e.Code {
	case infersvc.CodeNotFound:
		status = http.StatusNotFound
	case infersvc.CodeConflict, infersvc.CodeInUse, infersvc.CodeOffline, infersvc.CodeDigestMismatch, infersvc.CodeSizeMismatch, infersvc.CodeCanceled:
		status = http.StatusConflict
	case infersvc.CodeInvalid:
		status = http.StatusBadRequest
	case infersvc.CodeDisabled:
		status = http.StatusForbidden
	case infersvc.CodeUnsupported:
		status = http.StatusUnprocessableEntity
	case infersvc.CodeNetwork:
		status = http.StatusBadGateway
	}
	_ = c.Error(err).SetType(gin.ErrorTypePublic)
	c.JSON(status, ErrorResponse{Error: e.Message, Code: e.Code, Hint: e.Hint})
}

func (h *Handler) health(c *gin.Context) {
	ids := h.svc.IDs()
	if ids == nil {
		ids = []string{}
	}
	c.JSON(http.StatusOK, HealthResponse{Enabled: h.enabled(), Host: h.svc.HostInfo(), Dir: h.svc.Dir(),
		Serving: ids, Models: h.svc.States(), Jobs: h.svc.Jobs()})
}

func (h *Handler) catalog(c *gin.Context) {
	list, err := h.svc.Catalog(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, CatalogResponse{Models: list})
}

func (h *Handler) plan(c *gin.Context) {
	p, err := h.svc.Plan(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) locate(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.Locate(c.Query("engine"), c.Query("model")))
}

func (h *Handler) models(c *gin.Context) {
	c.JSON(http.StatusOK, ModelsResponse{Models: h.svc.Models(c.Request.Context())})
}

func (h *Handler) install(c *gin.Context) {
	var req infersvc.InstallRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, &infersvc.APIError{Code: infersvc.CodeInvalid, Message: "invalid request body: " + err.Error()})
			return
		}
	}
	job, err := h.svc.Install(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, job)
}

func (h *Handler) doctor(c *gin.Context) {
	rep, err := h.svc.Doctor(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, rep)
}

func (h *Handler) routes(c *gin.Context) {
	var req RoutesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, &infersvc.APIError{Code: infersvc.CodeInvalid, Message: "invalid request body: " + err.Error()})
		return
	}
	scenarios, err := h.svc.SetRoutes(c.Request.Context(), c.Param("id"), req.Scenarios,
		infersvc.RouteOptions{RequestModel: req.RequestModel, Fallback: req.Fallback})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, RoutesResponse{Scenarios: scenarios})
}

func (h *Handler) uninstall(c *gin.Context) {
	keep, _ := strconv.ParseBool(c.Query("keep_files"))
	removed, err := h.svc.Uninstall(c.Request.Context(), c.Param("id"), keep)
	if err != nil {
		fail(c, err)
		return
	}
	if removed == nil {
		removed = []string{}
	}
	c.JSON(http.StatusOK, UninstallResponse{Removed: removed})
}

func (h *Handler) jobs(c *gin.Context) {
	c.JSON(http.StatusOK, JobsResponse{Jobs: h.svc.Jobs()})
}

func (h *Handler) job(c *gin.Context) {
	j, ok := h.svc.Job(c.Param("id"))
	if !ok {
		fail(c, &infersvc.APIError{Code: infersvc.CodeNotFound, Message: "no job " + c.Param("id")})
		return
	}
	c.JSON(http.StatusOK, j)
}

func (h *Handler) cancel(c *gin.Context) {
	j, ok := h.svc.CancelJob(c.Param("id"))
	if !ok {
		fail(c, &infersvc.APIError{Code: infersvc.CodeNotFound, Message: "no job " + c.Param("id")})
		return
	}
	c.JSON(http.StatusOK, j)
}

// events streams a job's progress. Reconnect with ?after=<last seq>; the
// stream also ends when the switch is turned off.
func (h *Handler) events(c *gin.Context) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	replay, ch, stop, ok := h.svc.SubscribeJob(c.Param("id"), after)
	if !ok {
		fail(c, &infersvc.APIError{Code: infersvc.CodeNotFound, Message: "no job " + c.Param("id")})
		return
	}
	defer stop()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	for _, ev := range replay {
		writeEvent(c, ev)
	}
	c.Writer.Flush()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-ticker.C:
			if !h.enabled() {
				return
			}
		case ev, open := <-ch:
			if !open {
				return
			}
			writeEvent(c, ev)
		}
	}
}

func writeEvent(c *gin.Context, ev infersvc.InferJobEvent) {
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	fmt.Fprintf(c.Writer, "id: %d\ndata: %s\n\n", ev.Seq, data)
	c.Writer.Flush()
}

func (h *Handler) settings(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.Settings())
}

func (h *Handler) updateSettings(c *gin.Context) {
	var req infersvc.InferSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, &infersvc.APIError{Code: infersvc.CodeInvalid, Message: "invalid request body: " + err.Error()})
		return
	}
	out, err := h.svc.UpdateSettings(c.Request.Context(), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
