package servertransform

import (
	"encoding/json"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

const injectedServerToolsKey = "injected_server_tools"

// MCPToolInjectionTransform injects Tingly Box's enabled Server Tools into requests.
type MCPToolInjectionTransform struct {
	runtime *runtime.Runtime
}

func NewMCPToolInjectionTransform(rt *runtime.Runtime) *MCPToolInjectionTransform {
	return &MCPToolInjectionTransform{runtime: rt}
}

func (t *MCPToolInjectionTransform) Name() string { return "mcp_tool_injection" }

func (t *MCPToolInjectionTransform) Apply(ctx *protocoltransform.TransformContext) error {
	if t.runtime == nil {
		return nil
	}

	mcpTools := t.runtime.ListServerToolsForInjectionForFlags(ctx.Context, ctx.RuleFlags)
	if len(mcpTools) == 0 {
		return nil
	}

	switch req := ctx.Request.(type) {
	case *openai.ChatCompletionNewParams:
		req.Tools = mergeUniqueOpenAITools(req.Tools, mcpTools)
	case *anthropic.MessageNewParams:
		betaTools := request.ConvertOpenAIToAnthropicTools(mcpTools)
		if len(betaTools) == 0 {
			return nil
		}
		var toolsV1 []anthropic.ToolUnionParam
		if b, err := json.Marshal(betaTools); err == nil {
			_ = json.Unmarshal(b, &toolsV1)
		}
		if len(toolsV1) > 0 {
			req.Tools = mergeUniqueAnthropicV1Tools(req.Tools, toolsV1)
		}
	case *anthropic.BetaMessageNewParams:
		tools := request.ConvertOpenAIToAnthropicTools(mcpTools)
		if len(tools) > 0 {
			req.Tools = mergeUniqueAnthropicBetaTools(req.Tools, tools)
		}
	default:
		return nil // Responses and other protocols are deliberately not supported.
	}
	if ctx.Extra == nil {
		ctx.Extra = map[string]any{}
	}
	ctx.Extra[injectedServerToolsKey] = extractOpenAIToolNames(mcpTools)

	return nil
}

func extractOpenAIToolNames(tools []openai.ChatCompletionToolUnionParam) []string {
	if len(tools) == 0 {
		return nil
	}
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		if fn := t.GetFunction(); fn != nil && strings.TrimSpace(fn.Name) != "" {
			out = append(out, fn.Name)
		}
	}
	return out
}

func extractAnthropicV1ToolNames(tools []anthropic.ToolUnionParam) []string {
	if len(tools) == 0 {
		return nil
	}
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		if t.OfTool != nil && strings.TrimSpace(t.OfTool.Name) != "" {
			out = append(out, t.OfTool.Name)
		}
	}
	return out
}

func extractAnthropicBetaToolNames(tools []anthropic.BetaToolUnionParam) []string {
	if len(tools) == 0 {
		return nil
	}
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		if t.OfTool != nil && strings.TrimSpace(t.OfTool.Name) != "" {
			out = append(out, t.OfTool.Name)
		}
	}
	return out
}
