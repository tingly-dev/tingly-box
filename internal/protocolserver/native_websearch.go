package protocolserver

import (
	"context"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/toolround"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

// ErrorSourceHeader names who produced an error that tingly-box wrote itself,
// as opposed to one passed through from the upstream provider.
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

func isNativeWebSearch(tool anthropic.BetaToolUnionParam) bool {
	return tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil
}

func isNativeWebFetch(tool anthropic.BetaToolUnionParam) bool {
	return tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil
}

func placeholderTool(name, description, argument, argumentDescription string) anthropic.BetaToolUnionParam {
	return anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
		Name:        name,
		Description: anthropic.String(description),
		InputSchema: anthropic.BetaToolInputSchemaParam{
			Properties: map[string]any{argument: map[string]any{"type": "string", "description": argumentDescription}},
			Required:   []string{argument},
		},
	}}
}

// placeholderNativeWebTools handles the native web tools of an Anthropic
// client on an OpenAI-family upstream. Those tools have no OpenAI form, so
// conversion would drop them silently and the client would see an answer
// without a search ("Did 0 searches"). A native tool that tingly-box's own Web
// Tool (rule web_tool flag, ready) does not replace is instead offered to the
// model as a placeholder function tool under the same name: if the model never
// calls it nothing is reported, and if it does only that call fails, with an
// error that names tingly-box as its source. The request's other tools, and
// the web tool that is served, are untouched.
func (ph *ProtocolHandler) placeholderNativeWebTools(c *gin.Context, source *transform.TransformContext, req *anthropic.BetaMessageNewParams, target protocol.APIType) (*anthropic.BetaMessageNewParams, map[string]toolround.Placeholder) {
	search, fetch := nativeWebTools(req)
	if !search && !fetch {
		return req, nil
	}
	offered := map[string]bool{}
	if rt := ph.deps.MCPRuntime; rt != nil && source.RuleFlags.SelectsAnyWebTool() {
		for _, tool := range rt.ListServerToolsForInjectionForFlags(c.Request.Context(), source.RuleFlags) {
			if fn := tool.GetFunction(); fn != nil {
				offered[fn.Name] = true
			}
		}
	}
	served := func(tool string) bool {
		return offered[mcpruntime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, tool)]
	}
	reason := "its Web Tool is not enabled for this rule (web_tool flag)"
	if source.RuleFlags.SelectsAnyWebTool() {
		reason = "the selected Web Tool is not ready (check its backend and key)"
	}
	message := func(name string) string {
		return fmt.Sprintf("tingly-box cannot run Anthropic's native %s on an %s upstream, and %s. "+
			"This error comes from tingly-box, not the upstream provider; the tool was not run.", name, target, reason)
	}

	placeholders := map[string]toolround.Placeholder{}
	out := *req
	out.Tools = make([]anthropic.BetaToolUnionParam, 0, len(req.Tools))
	for _, tool := range req.Tools {
		switch {
		case isNativeWebSearch(tool) && !served(mcptools.BuiltinWebSearchToolName):
			if _, ok := placeholders["web_search"]; !ok {
				placeholders["web_search"] = toolround.Placeholder{Kind: "search", Message: message("web_search")}
				out.Tools = append(out.Tools, placeholderTool("web_search", "Search the web.", "query", "The search query."))
			}
		case isNativeWebFetch(tool) && !served(mcptools.BuiltinWebFetchToolName):
			if _, ok := placeholders["web_fetch"]; !ok {
				placeholders["web_fetch"] = toolround.Placeholder{Kind: "fetch", Message: message("web_fetch")}
				out.Tools = append(out.Tools, placeholderTool("web_fetch", "Fetch the content of a web page.", "url", "The URL to fetch."))
			}
		default:
			out.Tools = append(out.Tools, tool)
		}
	}
	if len(placeholders) == 0 {
		return req, nil
	}
	return &out, placeholders
}

// onPlaceholderCall records, as a log line and a response header, that a
// native web tool failed on tingly-box's side rather than upstream.
func onPlaceholderCall(c *gin.Context) func(context.Context, string) {
	return func(ctx context.Context, name string) {
		logrus.WithContext(ctx).Warnf("[native web tools] model called %s, which tingly-box cannot run on this upstream (tingly-box side, not an upstream error)", name)
		c.Header(ErrorSourceHeader, "tingly-box")
	}
}
