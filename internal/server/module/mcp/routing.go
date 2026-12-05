package mcp

import (
	"net/http"

	"github.com/gin-gonic/gin"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
)

type MCPRoutingResponse struct {
	Success bool                       `json:"success"`
	Routing mcpruntime.RoutingSnapshot `json:"routing"`
	Error   string                     `json:"error,omitempty"`
}

func (h *Handler) GetRouting(c *gin.Context) {
	if h.runtime == nil || h.cfg == nil {
		c.JSON(http.StatusServiceUnavailable, MCPRoutingResponse{Error: "MCP runtime unavailable"})
		return
	}
	routing := h.runtime.Routing(c.Request.Context())
	c.JSON(http.StatusOK, MCPRoutingResponse{Success: true, Routing: routing})
}
