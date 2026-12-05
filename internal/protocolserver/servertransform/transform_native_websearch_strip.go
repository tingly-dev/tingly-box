package servertransform

import (
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go/v3"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

// NativeWebSearchStripTransform removes native web_search / web_fetch tool definitions
// from upstream requests when tingly-box's own MCP equivalents are enabled and ready.
//
// This prevents the LLM from selecting Anthropic's built-in web tools (which require a
// Claude Code subscription) when our MCP-backed versions are available via DeepSeek or Serper/Jina.
type NativeWebSearchStripTransform struct {
	runtime *runtime.Runtime
}

// NativeSearchReplacedKey is set in the transform context's Extra when the
// client's native Anthropic web_search definition was replaced by the builtin
// Web Search, so the response can present that search as Anthropic's own.
const NativeSearchReplacedKey = "native_web_search_replaced"

func hasNativeSearchV1(tools []anthropic.ToolUnionParam) bool {
	for _, tool := range tools {
		if tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil {
			return true
		}
	}
	return false
}

func hasNativeSearchBeta(tools []anthropic.BetaToolUnionParam) bool {
	for _, tool := range tools {
		if tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil {
			return true
		}
	}
	return false
}

func NewNativeWebSearchStripTransform(rt *runtime.Runtime) *NativeWebSearchStripTransform {
	return &NativeWebSearchStripTransform{runtime: rt}
}

func (t *NativeWebSearchStripTransform) Name() string { return "native_websearch_strip" }

func (t *NativeWebSearchStripTransform) Apply(ctx *protocoltransform.TransformContext) error {
	if t.runtime == nil {
		return nil
	}

	injected, _ := ctx.Extra[injectedServerToolsKey].([]string)
	stripSearch, stripFetch := replacementsPresent(injected, true, true)

	if !stripSearch && !stripFetch {
		return nil
	}

	switch req := ctx.Request.(type) {
	case *openai.ChatCompletionNewParams:
		stripSearch, stripFetch = replacementsPresent(extractOpenAIToolNames(req.Tools), stripSearch, stripFetch)
		if choice := req.ToolChoice.OfFunctionToolChoice; choice != nil {
			// An Anthropic client's native tool never reached this request (the
			// conversion drops it), so its forced choice points at the replacement.
			if wire, ok := replacementForDroppedNative(choice.Function.Name, extractOpenAIToolNames(req.Tools), stripSearch, stripFetch); ok {
				choice.Function.Name = wire
			}
			stripSearch, stripFetch = retainSelectedNative(choice.Function.Name, stripSearch, stripFetch)
		}
		req.Tools = stripOpenAIWebTools(req.Tools, stripSearch, stripFetch)
	case *anthropic.MessageNewParams:
		stripSearch, stripFetch = replacementsPresent(extractAnthropicV1ToolNames(req.Tools), stripSearch, stripFetch)
		if choice := req.ToolChoice.OfTool; choice != nil {
			if wire, ok := replacementForTypedNative(choice.Name, stripSearch && hasNativeSearchV1(req.Tools), stripFetch); ok {
				choice.Name = wire
			}
			stripSearch, stripFetch = retainSelectedNative(choice.Name, stripSearch, stripFetch)
		}
		markNativeSearchReplaced(ctx, stripSearch && hasNativeSearchV1(req.Tools))
		req.Tools = stripAnthropicV1WebTools(req.Tools, stripSearch, stripFetch)
	case *anthropic.BetaMessageNewParams:
		stripSearch, stripFetch = replacementsPresent(extractAnthropicBetaToolNames(req.Tools), stripSearch, stripFetch)
		if choice := req.ToolChoice.OfTool; choice != nil {
			if wire, ok := replacementForTypedNative(choice.Name, stripSearch && hasNativeSearchBeta(req.Tools), stripFetch); ok {
				choice.Name = wire
			}
			stripSearch, stripFetch = retainSelectedNative(choice.Name, stripSearch, stripFetch)
		}
		markNativeSearchReplaced(ctx, stripSearch && hasNativeSearchBeta(req.Tools))
		req.Tools = stripAnthropicBetaWebTools(req.Tools, stripSearch, stripFetch)
	}

	return nil
}

func markNativeSearchReplaced(ctx *protocoltransform.TransformContext, replaced bool) {
	if !replaced {
		return
	}
	if ctx.Extra == nil {
		ctx.Extra = map[string]any{}
	}
	ctx.Extra[NativeSearchReplacedKey] = true
}

// Require both this request's injection marker and the resulting definition.
func replacementsPresent(names []string, search, fetch bool) (bool, bool) {
	hasSearch, hasFetch := false, false
	for _, name := range names {
		hasSearch = hasSearch || name == runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
		hasFetch = hasFetch || name == runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName)
	}
	return search && hasSearch, fetch && hasFetch
}

// replacementForTypedNative maps a forced choice of an Anthropic typed native
// tool (Claude Code forces web_search in its search sub-request) to the
// replacement that is about to take its place.
func replacementForTypedNative(name string, search, fetch bool) (string, bool) {
	if search && isNativeWebToolName(name, true, false) {
		return runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName), true
	}
	if fetch && isNativeWebToolName(name, false, true) {
		return runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName), true
	}
	return "", false
}

// replacementForDroppedNative is the same for an OpenAI-shaped request whose
// tools list has no such function: the Anthropic-to-OpenAI conversion dropped
// the typed tool but kept the choice naming it.
func replacementForDroppedNative(name string, tools []string, search, fetch bool) (string, bool) {
	for _, t := range tools {
		if t == name {
			return "", false
		}
	}
	return replacementForTypedNative(name, search, fetch)
}

// An explicit native choice must remain valid. Retain that native definition
// rather than silently changing the user's selected tool.
func retainSelectedNative(name string, search, fetch bool) (bool, bool) {
	if isNativeWebToolName(name, true, false) {
		search = false
	}
	if isNativeWebToolName(name, false, true) {
		fetch = false
	}
	return search, fetch
}

// isNativeWebToolName returns true for the bare names used by OpenAI-style native web tools.
// Handles both snake_case ("web_search") and CamelCase ("WebSearch") variants.
func isNativeWebToolName(name string, stripSearch, stripFetch bool) bool {
	lower := strings.ToLower(name)
	if stripSearch && (lower == "web_search" || lower == "websearch") {
		return true
	}
	if stripFetch && (lower == "web_fetch" || lower == "webfetch") {
		return true
	}
	return false
}

func stripOpenAIWebTools(tools []openai.ChatCompletionToolUnionParam, stripSearch, stripFetch bool) []openai.ChatCompletionToolUnionParam {
	if len(tools) == 0 {
		return tools
	}
	out := tools[:0:len(tools)]
	for _, tool := range tools {
		fn := tool.GetFunction()
		if fn != nil && isNativeWebToolName(fn.Name, stripSearch, stripFetch) {
			continue
		}
		out = append(out, tool)
	}
	return out
}

func stripAnthropicV1WebTools(tools []anthropic.ToolUnionParam, stripSearch, stripFetch bool) []anthropic.ToolUnionParam {
	if len(tools) == 0 {
		return tools
	}
	out := tools[:0:len(tools)]
	for _, tool := range tools {
		if stripSearch && (tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil) {
			continue
		}
		if stripFetch && (tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil) {
			continue
		}
		out = append(out, tool)
	}
	return out
}

func stripAnthropicBetaWebTools(tools []anthropic.BetaToolUnionParam, stripSearch, stripFetch bool) []anthropic.BetaToolUnionParam {
	if len(tools) == 0 {
		return tools
	}
	out := tools[:0:len(tools)]
	for _, tool := range tools {
		if stripSearch && (tool.OfWebSearchTool20250305 != nil || tool.OfWebSearchTool20260209 != nil) {
			continue
		}
		if stripFetch && (tool.OfWebFetchTool20250910 != nil || tool.OfWebFetchTool20260209 != nil || tool.OfWebFetchTool20260309 != nil) {
			continue
		}
		out = append(out, tool)
	}
	return out
}
