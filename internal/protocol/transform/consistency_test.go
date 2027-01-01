package transform

import (
	"strings"
	"testing"
	"unicode/utf8"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestNewConsistencyTransform(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)
	assert.Equal(t, "consistency_normalize", ct.Name())
	assert.Equal(t, protocol.TypeOpenAIChat, ct.targetAPIStyle)
}

func TestConsistencyTransform_Apply_OpenAIChat(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)

	req := newOpenAIRequest("gpt-4", 1024)
	req.Temperature = param.Opt[float64]{Value: 0.7}
	req.TopP = param.Opt[float64]{Value: 0.9}

	ctx := &TransformContext{Request: req}

	err := ct.Apply(ctx)
	require.NoError(t, err)
	assert.Equal(t, req, ctx.Request)
}

func TestConsistencyTransform_Apply_UnknownAPIStyle(t *testing.T) {
	ct := NewConsistencyTransform("unknown_style")
	ctx := &TransformContext{Request: &openai.ChatCompletionNewParams{}}

	err := ct.Apply(ctx)
	require.NoError(t, err)
}

func TestConsistencyTransform_normalizeToolSchemas(t *testing.T) {
	tests := []struct {
		name      string
		tools     []openai.ChatCompletionToolUnionParam
		wantTools bool
		checkType bool
		wantType  string
		wantEmpty bool
	}{
		{
			name:      "no tools",
			tools:     nil,
			wantTools: false,
		},
		{
			name: "tool without type - adds it",
			tools: []openai.ChatCompletionToolUnionParam{
				openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
					Name:        "search",
					Description: param.Opt[string]{Value: "Search"},
					Parameters: map[string]interface{}{
						"properties": map[string]interface{}{
							"query": map[string]interface{}{"type": "string"},
						},
					},
				}),
			},
			wantTools: true,
			checkType: true,
			wantType:  "object",
		},
		{
			name: "empty parameters",
			tools: []openai.ChatCompletionToolUnionParam{
				openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
					Name:        "simple",
					Description: param.Opt[string]{Value: "Simple tool"},
					Parameters:  map[string]interface{}{},
				}),
			},
			wantTools: true,
			checkType: true,
			wantType:  "object",
			wantEmpty: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := NewConsistencyTransform(protocol.TypeOpenAIChat)
			req := newOpenAIRequest("gpt-4", 1024)
			req.Tools = tt.tools
			ctx := &TransformContext{Request: req}

			err := ct.Apply(ctx)
			require.NoError(t, err)

			if tt.wantTools {
				assert.NotNil(t, req.Tools)
				if tt.checkType {
					parameters := req.Tools[0].OfFunction.Function.Parameters
					assert.Equal(t, tt.wantType, parameters["type"])
					if tt.wantEmpty {
						assert.Equal(t, map[string]interface{}{}, parameters["properties"])
					}
				}
			}
		})
	}
}

func TestConsistencyTransform_normalizeResponseToolSchemas_EmptyParameters(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIResponses)
	req := &responses.ResponseNewParams{
		Model: "gpt-4o",
		Tools: []responses.ToolUnionParam{
			{OfFunction: &responses.FunctionToolParam{Name: "get_status"}},
		},
	}
	ctx := &TransformContext{Request: req}

	err := ct.Apply(ctx)
	require.NoError(t, err)

	parameters := req.Tools[0].OfFunction.Parameters
	assert.Equal(t, "object", parameters["type"])
	assert.Equal(t, map[string]interface{}{}, parameters["properties"])
}

func TestConsistencyTransform_normalizeToolSchemas_MultipleTools(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)

	tool1 := openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
		Name: "tool1",
		Parameters: map[string]interface{}{
			"properties": map[string]interface{}{
				"param1": map[string]interface{}{"type": "string"},
			},
		},
	})

	tool2 := openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
		Name: "tool2",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{"param2": map[string]interface{}{"type": "integer"}},
		},
	})

	tool3 := openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
		Name:       "tool3",
		Parameters: map[string]interface{}{},
	})

	req := newOpenAIRequest("gpt-4", 1024)
	req.Tools = []openai.ChatCompletionToolUnionParam{tool1, tool2, tool3}
	ctx := &TransformContext{Request: req}

	err := ct.Apply(ctx)
	require.NoError(t, err)

	// Check that type was added to tools with properties
	assert.Equal(t, "object", req.Tools[0].OfFunction.Function.Parameters["type"])
	assert.Equal(t, "object", req.Tools[1].OfFunction.Function.Parameters["type"])
	// Tool with empty params may have empty struct or nil - just check it exists
	assert.NotNil(t, req.Tools[2].OfFunction.Function.Parameters)
}

func TestConsistencyTransform_validateChat(t *testing.T) {
	tests := []struct {
		name        string
		temperature float64
		maxTokens   int64
		topP        float64
		wantErr     bool
		errField    string
		errContains string
	}{
		{
			name:        "valid request",
			temperature: 0.7,
			maxTokens:   1024,
			topP:        0.9,
			wantErr:     false,
		},
		{
			name:        "temperature too low",
			temperature: -0.5,
			maxTokens:   1024,
			wantErr:     true,
			errField:    "temperature",
			errContains: "between 0 and 2",
		},
		{
			name:        "temperature too high",
			temperature: 2.5,
			maxTokens:   1024,
			wantErr:     true,
			errField:    "temperature",
		},
		{
			name:        "max_tokens negative",
			maxTokens:   -100,
			wantErr:     true,
			errField:    "max_tokens",
			errContains: "non-negative",
		},
		{
			name:        "top_p too low",
			topP:        -0.1,
			maxTokens:   1024,
			wantErr:     true,
			errField:    "top_p",
			errContains: "between 0 and 1",
		},
		{
			name:      "top_p too high",
			topP:      1.5,
			maxTokens: 1024,
			wantErr:   true,
			errField:  "top_p",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := NewConsistencyTransform(protocol.TypeOpenAIChat)
			req := newOpenAIRequest("gpt-4", tt.maxTokens)
			req.Temperature = param.Opt[float64]{Value: tt.temperature}
			req.TopP = param.Opt[float64]{Value: tt.topP}
			ctx := &TransformContext{Request: req}

			err := ct.Apply(ctx)

			if tt.wantErr {
				require.Error(t, err)
				validationErr, ok := err.(*ValidationError)
				require.True(t, ok)
				assert.Equal(t, tt.errField, validationErr.Field)
				if tt.errContains != "" {
					assert.Contains(t, validationErr.Message, tt.errContains)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestConsistencyTransform_applyScenarioFlags_SkipUsage(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)

	req := newOpenAIRequest("gpt-4", 1024)
	req.StreamOptions = openai.ChatCompletionStreamOptionsParam{
		IncludeUsage: param.Opt[bool]{Value: true},
	}

	ctx := &TransformContext{
		Request:       req,
		ScenarioFlags: &typ.ScenarioFlags{SkipUsage: true},
		IsStreaming:   true,
	}

	err := ct.Apply(ctx)
	require.NoError(t, err)
	assert.False(t, req.StreamOptions.IncludeUsage.Value)
}

func TestConsistencyTransform_applyScenarioFlags_NonStreaming(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)

	req := newOpenAIRequest("gpt-4", 1024)
	req.StreamOptions = openai.ChatCompletionStreamOptionsParam{
		IncludeUsage: param.Opt[bool]{Value: true},
	}

	ctx := &TransformContext{
		Request:       req,
		ScenarioFlags: &typ.ScenarioFlags{SkipUsage: true},
		IsStreaming:   false,
	}

	err := ct.Apply(ctx)
	require.NoError(t, err)
	assert.True(t, req.StreamOptions.IncludeUsage.Value) // Should not modify
}

// A streaming Chat request always asks for usage, whatever the client sent:
// without include_usage the upstream reports none, and a Responses client or
// a Chat client that did not ask is recorded with estimated tokens and no
// cache usage (#3017).
func TestConsistencyTransform_StreamingAsksForUsage(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)

	req := newOpenAIRequest("gpt-4", 1024)
	require.NoError(t, ct.Apply(&TransformContext{Request: req, IsStreaming: true}))
	assert.True(t, req.StreamOptions.IncludeUsage.Value)

	nonStream := newOpenAIRequest("gpt-4", 1024)
	require.NoError(t, ct.Apply(&TransformContext{Request: nonStream}))
	assert.True(t, param.IsOmitted(nonStream.StreamOptions.IncludeUsage), "stream_options is for streaming requests only")
}

func TestConsistencyTransform_normalizeMessages_NoMessages(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)
	req := newOpenAIRequest("gpt-4", 1024)
	req.Messages = []openai.ChatCompletionMessageParamUnion{}
	ctx := &TransformContext{Request: req}

	err := ct.Apply(ctx)
	require.NoError(t, err)
}

func TestConsistencyTransform_WrongRequestType(t *testing.T) {
	ct := NewConsistencyTransform(protocol.TypeOpenAIChat)
	ctx := &TransformContext{Request: "not a chat completion"}

	err := ct.Apply(ctx)
	// Should return a ValidationError for wrong request type
	require.Error(t, err)
	validationErr, ok := err.(*ValidationError)
	require.True(t, ok, "error should be a ValidationError")
	assert.Equal(t, "request", validationErr.Field)
}

func TestConsistencyTransform_Placeholders(t *testing.T) {
	tests := []struct {
		name  string
		style protocol.APIType
		req   interface{}
	}{
		{
			"Responses API",
			protocol.TypeOpenAIResponses,
			&responses.ResponseNewParams{
				Model: "gpt-4o",
			},
		},
		{
			"Anthropic V1",
			protocol.TypeAnthropicV1,
			&anthropic.MessageNewParams{
				Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
				MaxTokens: int64(1024),
				Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("test"))},
			},
		},
		{
			"Anthropic Beta",
			protocol.TypeAnthropicBeta,
			&anthropic.BetaMessageNewParams{
				Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
				MaxTokens: int64(1024),
				Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock("test"))},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := NewConsistencyTransform(tt.style)
			ctx := &TransformContext{Request: tt.req}

			err := ct.Apply(ctx)
			require.NoError(t, err)
		})
	}
}

func TestValidationError_Error(t *testing.T) {
	tests := []struct {
		name         string
		err          *ValidationError
		wantContains []string
		notContains  []string
	}{
		{
			name: "with value",
			err: &ValidationError{
				Field:   "temperature",
				Message: "must be between 0 and 2",
				Value:   2.5,
			},
			wantContains: []string{"validation error", "temperature", "2.5"},
		},
		{
			name: "without value",
			err: &ValidationError{
				Field:   "model",
				Message: "is required",
			},
			wantContains: []string{"validation error", "model"},
			notContains:  []string{"value:"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errStr := tt.err.Error()
			for _, s := range tt.wantContains {
				assert.Contains(t, errStr, s)
			}
			for _, s := range tt.notContains {
				assert.NotContains(t, errStr, s)
			}
		})
	}
}

// TestConsistencyTransform_validateResponses guards that an out-of-range
// sampling value on a Responses request is rejected only when it is actually
// set: the previous `!Valid()` guard both skipped set values and could never
// fire for omitted ones.
func TestConsistencyTransform_validateResponses(t *testing.T) {
	tests := []struct {
		name    string
		req     *responses.ResponseNewParams
		wantErr bool
		field   string
	}{
		{name: "unset passes", req: &responses.ResponseNewParams{}},
		{name: "temperature 0 passes", req: &responses.ResponseNewParams{Temperature: param.NewOpt(0.0)}},
		{name: "temperature 3 rejected", req: &responses.ResponseNewParams{Temperature: param.NewOpt(3.0)}, wantErr: true, field: "temperature"},
		{name: "top_p 1.5 rejected", req: &responses.ResponseNewParams{TopP: param.NewOpt(1.5)}, wantErr: true, field: "top_p"},
		{name: "negative max_output_tokens rejected", req: &responses.ResponseNewParams{MaxOutputTokens: param.NewOpt(int64(-1))}, wantErr: true, field: "max_output_tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct := NewConsistencyTransform(protocol.TypeOpenAIResponses)
			err := ct.Apply(&TransformContext{Request: tt.req})
			if tt.wantErr {
				require.Error(t, err)
				validationErr, ok := err.(*ValidationError)
				require.True(t, ok)
				assert.Equal(t, tt.field, validationErr.Field)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestConsistencyTransform_LongToolCallIDsStayPairedAndDistinct(t *testing.T) {
	prefix := "call_" + strings.Repeat("x", 45)
	idA := prefix + "_first"
	idB := prefix + "_second"

	params := &responses.ResponseNewParams{
		Model: "m",
		Input: responses.ResponseNewParamsInputUnion{
			OfInputItemList: responses.ResponseInputParam{
				{OfFunctionCall: &responses.ResponseFunctionToolCallParam{CallID: idA, Name: "shell", Arguments: `{}`}},
				{OfFunctionCall: &responses.ResponseFunctionToolCallParam{CallID: idB, Name: "shell", Arguments: `{}`}},
				{OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
					CallID: param.NewOpt(idA),
					Output: responses.ResponseInputItemFunctionCallOutputOutputUnionParam{OfString: param.NewOpt("outA")},
				}},
				{OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
					CallID: param.NewOpt(idB),
					Output: responses.ResponseInputItemFunctionCallOutputOutputUnionParam{OfString: param.NewOpt("outB")},
				}},
			},
		},
	}

	chat := request.ConvertOpenAIResponsesToChat(params, 1024)
	require.NoError(t, NewConsistencyTransform(protocol.TypeOpenAIChat).Apply(&TransformContext{Request: chat}))
	require.Len(t, chat.Messages, 3)

	assistant := chat.Messages[0].OfAssistant
	require.NotNil(t, assistant)
	require.Len(t, assistant.ToolCalls, 2)
	callIDA := *assistant.ToolCalls[0].GetID()
	callIDB := *assistant.ToolCalls[1].GetID()

	toolA := chat.Messages[1].OfTool
	toolB := chat.Messages[2].OfTool
	require.NotNil(t, toolA)
	require.NotNil(t, toolB)

	assert.LessOrEqual(t, len(callIDA), maxToolCallIDLength)
	assert.LessOrEqual(t, len(callIDB), maxToolCallIDLength)
	assert.Equal(t, callIDA, toolA.ToolCallID, "first assistant tool_call id and tool_call_id must match")
	assert.Equal(t, callIDB, toolB.ToolCallID, "second assistant tool_call id and tool_call_id must match")
	assert.NotEqual(t, callIDA, callIDB, "distinct long call IDs sharing a 40-char prefix must not collide")
}

func TestConsistencyTransform_LongToolCallIDUTF8Boundary(t *testing.T) {
	nonASCII := "call_" + strings.Repeat("x", 25) + "\u00e9" + strings.Repeat("z", 20)

	params := &responses.ResponseNewParams{
		Model: "m",
		Input: responses.ResponseNewParamsInputUnion{
			OfInputItemList: responses.ResponseInputParam{
				{OfFunctionCall: &responses.ResponseFunctionToolCallParam{CallID: nonASCII, Name: "shell", Arguments: `{}`}},
				{OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
					CallID: param.NewOpt(nonASCII),
					Output: responses.ResponseInputItemFunctionCallOutputOutputUnionParam{OfString: param.NewOpt("out")},
				}},
			},
		},
	}

	chat := request.ConvertOpenAIResponsesToChat(params, 1024)
	require.NoError(t, NewConsistencyTransform(protocol.TypeOpenAIChat).Apply(&TransformContext{Request: chat}))
	require.Len(t, chat.Messages, 2)

	callID := *chat.Messages[0].OfAssistant.ToolCalls[0].GetID()
	toolID := chat.Messages[1].OfTool.ToolCallID

	assert.LessOrEqual(t, len(callID), maxToolCallIDLength)
	assert.True(t, utf8.ValidString(callID), "shortened tool_call id must remain valid UTF-8")
	assert.Equal(t, callID, toolID)
}
