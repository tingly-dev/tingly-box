package design

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/swagger"
)

type DesignHealthResponse struct {
	Status string `json:"status"`
}
type DesignErrorResponse struct {
	Error string `json:"error"`
}

// Register mounts only /design paths on the host's authenticated API group.
// The host must authorize each document target before dispatch. Nothing is
// mounted on the Box server until the host explicitly calls Register.
func (a *App) Register(api *swagger.RouteGroup) {
	api.GET("/design/health", func(c *gin.Context) { c.JSON(http.StatusOK, DesignHealthResponse{Status: "ok"}) },
		swagger.WithTags("design"), swagger.WithResponseModel(DesignHealthResponse{}))
	api.GET("/design/documents/:target", func(c *gin.Context) {
		d, err := a.Read(c.Request.Context(), c.Param("target"))
		respond(c, d, err)
	}, swagger.WithTags("design"), swagger.WithResponseModel(Document{}))
	api.POST("/design/evaluate", func(c *gin.Context) {
		var req EvaluateRequest
		if !decode(c, &req) {
			return
		}
		result, err := a.Evaluate(c.Request.Context(), req)
		respond(c, result, err)
	}, swagger.WithTags("design"), swagger.WithDescription("Evaluate JavaScript and stage a writeback without saving it"),
		swagger.WithRequestModel(EvaluateRequest{}), swagger.WithResponseModel(EvaluateResult{}))
	api.POST("/design/writebacks", func(c *gin.Context) {
		var req Writeback
		if !decode(c, &req) {
			return
		}
		d, err := a.Commit(c.Request.Context(), req)
		respond(c, d, err)
	}, swagger.WithTags("design"), swagger.WithDescription("Commit a JSON snapshot with revision and idempotency checks"),
		swagger.WithRequestModel(Writeback{}), swagger.WithResponseModel(Document{}))
}

func decode(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2*MaxPayloadBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		respond(c, nil, ErrInvalid)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		respond(c, nil, ErrInvalid)
		return false
	}
	return true
}

func respond(c *gin.Context, value any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, value)
		return
	}
	status, message := http.StatusInternalServerError, "design: internal error"
	switch {
	case errors.Is(err, ErrInvalid):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, ErrNotFound):
		status, message = http.StatusNotFound, err.Error()
	case errors.Is(err, ErrConflict):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, context.DeadlineExceeded):
		status, message = http.StatusRequestTimeout, "design: evaluation timed out"
	case errors.Is(err, context.Canceled):
		status, message = http.StatusRequestTimeout, "design: request canceled"
	}
	c.JSON(status, DesignErrorResponse{Error: message})
}
