package request

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"google.golang.org/genai"
)

// ConvertGoogleToAnthropicRequest converts Google Content and config to Anthropic format
func ConvertGoogleToAnthropicRequest(model string, contents []*genai.Content, config *genai.GenerateContentConfig) anthropic.MessageNewParams {
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		Messages:  []anthropic.MessageParam{},
		MaxTokens: int64(4096), // Default
	}

	// Set max_tokens
	if config != nil && config.MaxOutputTokens > 0 {
		params.MaxTokens = int64(config.MaxOutputTokens)
	}

	// Convert contents
	var systemParts []string

	for _, content := range contents {
		if content.Role == "system" {
			// System message → system instruction
			systemText := ConvertGooglePartsToString(content.Parts)
			if systemText != "" {
				systemParts = append(systemParts, systemText)
			}
		} else {
			// convertGoogleContentToAnthropic always returns a constructed
			// message (falling back to an empty user message), so no
			// marshal-based validity check is needed.
			params.Messages = append(params.Messages, convertGoogleContentToAnthropic(content))
		}
	}

	// Add system parts if any
	if len(systemParts) > 0 {
		params.System = make([]anthropic.TextBlockParam, len(systemParts))
		for i, part := range systemParts {
			params.System[i] = anthropic.TextBlockParam{Text: part}
		}
	}

	// Convert tools
	if config != nil && len(config.Tools) > 0 {
		for _, tool := range config.Tools {
			if len(tool.FunctionDeclarations) > 0 {
				params.Tools = ConvertGoogleToolsToAnthropic(tool.FunctionDeclarations)
				break
			}
		}
	}

	// Convert tool choice
	if config != nil && config.ToolConfig != nil && config.ToolConfig.FunctionCallingConfig != nil {
		params.ToolChoice = ConvertGoogleToolChoiceToAnthropic(config.ToolConfig.FunctionCallingConfig)
	}

	return params
}

// convertGoogleContentToAnthropic converts a Google Content to Anthropic message format
func convertGoogleContentToAnthropic(content *genai.Content) anthropic.MessageParam {
	var blocks []anthropic.ContentBlockParamUnion

	for _, part := range content.Parts {
		// Handle text parts
		if part.Text != "" {
			blocks = append(blocks, anthropic.NewTextBlock(part.Text))
		}

		// Handle function calls
		if part.FunctionCall != nil {
			// A call without args has a nil map, which would marshal as
			// "input": null; Anthropic requires an object.
			args := part.FunctionCall.Args
			if args == nil {
				args = map[string]any{}
			}
			blocks = append(blocks,
				anthropic.NewToolUseBlock(part.FunctionCall.ID, args, part.FunctionCall.Name),
			)
		}

		// Handle function responses (tool results)
		if part.FunctionResponse != nil {
			// Convert to tool_result block (in USER role)
			resultText := ""

			// Google's FunctionResponse has a Response field with the actual data
			if part.FunctionResponse.Response != nil {
				// Check if it has "output" key, if so, use that directly
				if output, exists := part.FunctionResponse.Response["output"]; exists {
					if outputStr, ok := output.(string); ok {
						resultText = outputStr
					} else {
						// Output is not a string, marshal the whole response
						if responseBytes, err := json.Marshal(part.FunctionResponse.Response); err == nil {
							resultText = string(responseBytes)
						}
					}
				} else {
					// No "output" key, use the whole response as JSON
					if responseBytes, err := json.Marshal(part.FunctionResponse.Response); err == nil {
						resultText = string(responseBytes)
					}
				}
			}

			// Return as user message with tool_result
			return anthropic.NewUserMessage(
				anthropic.NewToolResultBlock(part.FunctionResponse.Name, resultText, false),
			)
		}
	}

	// Build the message based on role
	if content.Role == "user" {
		return anthropic.NewUserMessage(blocks...)
	} else if content.Role == "model" {
		return anthropic.NewAssistantMessage(blocks...)
	}

	return anthropic.NewUserMessage()
}

func ConvertGoogleToolsToAnthropic(funcs []*genai.FunctionDeclaration) []anthropic.ToolUnionParam {
	if len(funcs) == 0 {
		return nil
	}

	out := make([]anthropic.ToolUnionParam, 0, len(funcs))

	for _, f := range funcs {
		// Convert Google Schema to Anthropic input schema
		var inputSchema anthropic.ToolInputSchemaParam
		if f.Parameters != nil {
			if schemaBytes, err := json.Marshal(f.Parameters); err == nil {
				_ = json.Unmarshal(schemaBytes, &inputSchema)
			}
		}

		tool := anthropic.ToolUnionParam{
			OfTool: &anthropic.ToolParam{
				Name:        f.Name,
				Description: anthropic.Opt(f.Description),
				InputSchema: inputSchema,
			},
		}
		out = append(out, tool)
	}

	return out
}

func ConvertGoogleToolChoiceToAnthropic(config *genai.FunctionCallingConfig) anthropic.ToolChoiceUnionParam {
	switch config.Mode {
	case genai.FunctionCallingConfigModeAuto:
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	case genai.FunctionCallingConfigModeAny:
		if len(config.AllowedFunctionNames) > 0 {
			return anthropic.ToolChoiceParamOfTool(config.AllowedFunctionNames[0])
		}
		// Any mode without specific functions - map to auto
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	case genai.FunctionCallingConfigModeNone:
		// Anthropic doesn't have a direct "none" mode, so we don't pass tools
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	default:
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	}
}
