package protocolserver

import (
	"fmt"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

// ErrorSourceHeader names who produced an error response that tingly-box
// wrote itself, as opposed to one passed through from the upstream provider.
const ErrorSourceHeader = "X-Tingly-Error-Source"

// nativeWebTools reports whether the request carries Anthropic's server-side
// web_search / web_fetch tool definitions.
func nativeWebTools(req *anthropic.BetaMessageNewParams) (search, fetch bool) {
	for _, tool := range req.Tools {
		search = search || tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil
		fetch = fetch || tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil
	}
	return search, fetch
}

// nativeSearchWireName is the model-facing name of tingly-box's own Web Search.
func nativeSearchWireName() string {
	return mcpruntime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
}

// rejectUnservedNativeWebTools answers an Anthropic client's native web
// search / fetch on an OpenAI-family upstream. Those tools have no OpenAI
// form, so converting the request would silently drop them and the client
// would get an answer without any search ("Did 0 searches"). They are served
// only when the rule's web_tool flag selects tingly-box's own tool and it is
// ready. When none of the request's native web tools can be served, the
// request fails here with an error that names tingly-box, not the upstream,
// as its source; when only some can, the others are dropped with a warning.
// It reports whether it wrote an error.
func (ph *ProtocolHandler) rejectUnservedNativeWebTools(c *gin.Context, source *transform.TransformContext, req *anthropic.BetaMessageNewParams, target protocol.APIType) bool {
	search, fetch := nativeWebTools(req)
	if !search && !fetch {
		return false
	}
	offered := map[string]bool{}
	if rt := ph.deps.MCPRuntime; rt != nil && source.RuleFlags.SelectsAnyWebTool() {
		for _, tool := range rt.ListServerToolsForInjectionForFlags(c.Request.Context(), source.RuleFlags) {
			if fn := tool.GetFunction(); fn != nil {
				offered[fn.Name] = true
			}
		}
	}
	var missing []string
	served := 0
	for _, w := range []struct {
		native bool
		name   string
		label  string
	}{
		{search, mcptools.BuiltinWebSearchToolName, "web_search"},
		{fetch, mcptools.BuiltinWebFetchToolName, "web_fetch"},
	} {
		if !w.native {
			continue
		}
		if offered[mcpruntime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, w.name)] {
			served++
		} else {
			missing = append(missing, w.label)
		}
	}
	if len(missing) == 0 {
		return false
	}
	if served > 0 {
		// Part of the request still works; the rest is dropped by conversion.
		logrus.WithContext(c.Request.Context()).Warnf("[native web tools] %v dropped on %s upstream: no matching tingly-box Web Tool is selected and ready (tingly-box side, not an upstream error)", missing, target)
		return false
	}
	reason := "its Web Tool is not enabled for this rule (web_tool flag)"
	if source.RuleFlags.SelectsAnyWebTool() {
		reason = "the selected Web Tool is not ready (check its backend and key)"
	}
	message := fmt.Sprintf("tingly-box cannot serve Anthropic's native %v tool on an %s upstream, and %s. "+
		"This error comes from tingly-box, not the upstream provider; the request was not sent.", missing, target, reason)
	logrus.WithContext(c.Request.Context()).Warnf("[native web tools] rejected %v on %s upstream: %s", missing, target, reason)
	c.Header(ErrorSourceHeader, "tingly-box")
	writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{Error: ErrorDetail{
		Message: message,
		Type:    "invalid_request_error",
		Code:    "tingly_box_unsupported_server_tool",
	}})
	return true
}
