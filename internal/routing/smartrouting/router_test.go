package smartrouting

import (
	"encoding/json"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
)

func TestSmartRouting_Integration_OpenAI(t *testing.T) {
	// Create router with a rule that routes models containing "gpt" to a specific provider
	router, err := NewRouter([]SmartRouting{
		{
			Description: "Route gpt models to openai-provider",
			Ops: []SmartOp{
				{
					Position:  PositionModel,
					Operation: OpModelContains,
					Value:     "gpt",
				},
			},
			Services: []*loadbalance.Service{
				{
					Provider: "openai-provider",
					Model:    "gpt-4",
					Weight:   1,
					Active:   true,
				},
			},
		},
	})
	require.NoError(t, err)

	// Create a realistic OpenAI request
	req := &openai.ChatCompletionNewParams{
		Model: openai.ChatModel("gpt-4o"),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a helpful assistant."),
			openai.UserMessage("What is the capital of France?"),
		},
		MaxTokens: openai.Opt(int64(100)),
	}

	// Extract context and evaluate
	ctx := ExtractContext(req)
	services, matched := router.EvaluateRequest(ctx)

	require.True(t, matched, "should match the gpt routing rule")
	require.Len(t, services, 1)
	require.Equal(t, "openai-provider", services[0].Provider)
	require.Equal(t, "gpt-4", services[0].Model)
	require.Equal(t, "gpt-4o", ctx.Model)
	require.Equal(t, "You are a helpful assistant.", ctx.SystemMessages[0])
	require.Equal(t, "What is the capital of France?", ctx.UserMessages[0])
}

func TestSmartRouting_Integration_Anthropic(t *testing.T) {
	// Create router with rules for thinking mode and haiku model
	router, err := NewRouter([]SmartRouting{
		{
			Description: "Route thinking enabled requests to thinking-provider",
			Ops: []SmartOp{
				{
					Position:  PositionThinking,
					Operation: OpThinkingEnabled,
					Value:     "true",
				},
			},
			Services: []*loadbalance.Service{
				{
					Provider: "thinking-provider",
					Model:    "claude-3-5-sonnet-20241022",
					Weight:   1,
					Active:   true,
				},
			},
		},
		{
			Description: "Route haiku models to haiku-provider",
			Ops: []SmartOp{
				{
					Position:  PositionModel,
					Operation: OpModelContains,
					Value:     "haiku",
				},
			},
			Services: []*loadbalance.Service{
				{
					Provider: "haiku-provider",
					Model:    "claude-3-5-haiku-20241022",
					Weight:   1,
					Active:   true,
				},
			},
		},
	})
	require.NoError(t, err)

	// Test with thinking enabled
	reqThinking := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 100,
		Thinking: anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{
				BudgetTokens: 10000,
			},
		},
		System: []anthropic.TextBlockParam{
			{Text: "You are a helpful assistant."},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("Explain quantum computing")),
		},
	}

	ctx := ExtractContext(reqThinking)
	services, matched := router.EvaluateRequest(ctx)

	require.True(t, matched, "should match the thinking routing rule")
	require.Len(t, services, 1)
	require.Equal(t, "thinking-provider", services[0].Provider)
	require.True(t, ctx.ThinkingEnabled)

	// Test with haiku model
	reqHaiku := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-haiku-20241022"),
		MaxTokens: 100,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("Hello!")),
		},
	}

	ctx = ExtractContext(reqHaiku)
	services, matched = router.EvaluateRequest(ctx)

	require.True(t, matched, "should match the haiku routing rule")
	require.Len(t, services, 1)
	require.Equal(t, "haiku-provider", services[0].Provider)
}

func TestSmartRouting_Integration_Anthropic_ImageContent(t *testing.T) {
	// Test with image content
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 100,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(
				anthropic.NewTextBlock("What's in this image?"),
				anthropic.NewImageBlockBase64("image/jpeg", "/9j/4AAQ..."),
			),
		},
	}

	ctx := ExtractContext(req)
	require.Equal(t, "image", ctx.LatestContentType)
}

func TestValidateSmartOp(t *testing.T) {
	tests := []struct {
		name    string
		op      SmartOp
		wantErr bool
	}{
		{
			name: "valid model contains",
			op: SmartOp{
				Position:  PositionModel,
				Operation: OpModelContains,
				Value:     "haiku",
			},
			wantErr: false,
		},
		{
			name: "valid thinking enabled",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "true",
			},
			wantErr: false,
		},
		{
			name: "valid token ge",
			op: SmartOp{
				Position:  PositionToken,
				Operation: OpTokenGe,
				Value:     "6000",
			},
			wantErr: false,
		},
		{
			name: "invalid position",
			op: SmartOp{
				Position:  SmartOpPosition("invalid"),
				Operation: "contains",
				Value:     "test",
			},
			wantErr: true,
		},
		{
			name: "invalid operation for position",
			op: SmartOp{
				Position:  PositionModel,
				Operation: "any_contains",
				Value:     "test",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSmartOp(&tt.op)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSmartOp() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateSmartRouting(t *testing.T) {
	tests := []struct {
		name    string
		rule    SmartRouting
		wantErr bool
	}{
		{
			name: "valid rule",
			rule: SmartRouting{
				Description: "Test rule",
				Ops: []SmartOp{
					{
						Position:  PositionModel,
						Operation: OpModelContains,
						Value:     "haiku",
					},
				},
				Services: []*loadbalance.Service{
					{
						Provider: "provider-1",
						Model:    "gpt-4",
						Weight:   1,
						Active:   true,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "empty description",
			rule: SmartRouting{
				Description: "",
				Ops: []SmartOp{
					{
						Position:  PositionModel,
						Operation: OpModelContains,
						Value:     "haiku",
					},
				},
				Services: []*loadbalance.Service{
					{
						Provider: "provider-1",
						Model:    "gpt-4",
						Weight:   1,
						Active:   true,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "empty ops",
			rule: SmartRouting{
				Description: "Test rule",
				Ops:         []SmartOp{},
				Services: []*loadbalance.Service{
					{
						Provider: "provider-1",
						Model:    "gpt-4",
						Weight:   1,
						Active:   true,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "empty services",
			rule: SmartRouting{
				Description: "Test rule",
				Ops: []SmartOp{
					{
						Position:  PositionModel,
						Operation: OpModelContains,
						Value:     "haiku",
					},
				},
				Services: []*loadbalance.Service{},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSmartRouting(&tt.rule)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSmartRouting() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewRouter(t *testing.T) {
	tests := []struct {
		name    string
		rules   []SmartRouting
		wantErr bool
	}{
		{
			name: "valid rules",
			rules: []SmartRouting{
				{
					Description: "Rule 1",
					Ops: []SmartOp{
						{
							Position:  PositionModel,
							Operation: OpModelContains,
							Value:     "haiku",
						},
					},
					Services: []*loadbalance.Service{
						{
							Provider: "provider-1",
							Model:    "gpt-4",
							Weight:   1,
							Active:   true,
						},
					},
				},
			},
			wantErr: false,
		},
		{
			name:    "empty rules",
			rules:   []SmartRouting{},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, err := NewRouter(tt.rules)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewRouter() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && router == nil {
				t.Errorf("NewRouter() returned nil router")
			}
		})
	}
}

func TestRouter_EvaluateRequest(t *testing.T) {
	router, err := NewRouter([]SmartRouting{
		{
			Description: "Route haiku models",
			Ops: []SmartOp{
				{
					Position:  PositionModel,
					Operation: OpModelContains,
					Value:     "haiku",
				},
			},
			Services: []*loadbalance.Service{
				{
					Provider: "haiku-provider",
					Model:    "claude-3-5-haiku-20241022",
					Weight:   1,
					Active:   true,
				},
			},
		},
	})
	require.NoError(t, err)

	tests := []struct {
		name         string
		ctx          *RequestContext
		wantMatch    bool
		wantProvider string
	}{
		{
			name: "matches haiku model",
			ctx: &RequestContext{
				Model: "claude-3-5-haiku-20241022",
			},
			wantMatch:    true,
			wantProvider: "haiku-provider",
		},
		{
			name: "no match",
			ctx: &RequestContext{
				Model: "gpt-4",
			},
			wantMatch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			services, matched := router.EvaluateRequest(tt.ctx)
			if matched != tt.wantMatch {
				t.Errorf("Router.EvaluateRequest() matched = %v, want %v", matched, tt.wantMatch)
			}
			if matched && len(services) > 0 && services[0].Provider != tt.wantProvider {
				t.Errorf("Router.EvaluateRequest() provider = %v, want %v", services[0].Provider, tt.wantProvider)
			}
		})
	}
}

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		text string
		want int
	}{
		{"", 0},
		{"hello", 1},       // 5 chars / 4 = 1
		{"hello world", 2}, // 11 chars / 4 = 2
		{"This is a longer text with more words to estimate tokens properly", 16},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			if got := EstimateTokens(tt.text); got != tt.want {
				t.Errorf("EstimateTokens() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSmartOpTypeSafeGetters(t *testing.T) {
	tests := []struct {
		name    string
		op      SmartOp
		wantErr bool
	}{
		{
			name: "valid string op",
			op: SmartOp{
				Position:  PositionModel,
				Operation: OpModelContains,
				Value:     "gpt",
				Meta: SmartOpMeta{
					Type: ValueTypeString,
				},
			},
			wantErr: false,
		},
		{
			name: "valid int op",
			op: SmartOp{
				Position:  PositionToken,
				Operation: OpTokenGe,
				Value:     "6000",
				Meta: SmartOpMeta{
					Type: ValueTypeInt,
				},
			},
			wantErr: false,
		},
		{
			name: "valid bool op with true",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "true",
				Meta: SmartOpMeta{
					Type: ValueTypeBool,
				},
			},
			wantErr: false,
		},
		{
			name: "valid bool op with false",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "false",
				Meta: SmartOpMeta{
					Type: ValueTypeBool,
				},
			},
			wantErr: false,
		},
		{
			name: "valid bool op empty",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "",
				Meta: SmartOpMeta{
					Type: ValueTypeBool,
				},
			},
			wantErr: false,
		},
		{
			name: "invalid int value",
			op: SmartOp{
				Position:  PositionToken,
				Operation: OpTokenGe,
				Value:     "not_a_number",
				Meta: SmartOpMeta{
					Type: ValueTypeInt,
				},
			},
			wantErr: true,
		},
		{
			name: "invalid bool value",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "invalid",
				Meta: SmartOpMeta{
					Type: ValueTypeBool,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test appropriate getter based on type
			var err error
			{
				switch tt.op.Meta.Type {
				case ValueTypeString:
					_, err = tt.op.String()
				case ValueTypeInt:
					_, err = tt.op.Int()
				case ValueTypeBool:
					_, err = tt.op.Bool()
				default:
					// No type specified, use String()
					_, err = tt.op.String()
				}
			}

			if (err != nil) != tt.wantErr {
				t.Errorf("getter error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateOpValueType(t *testing.T) {
	tests := []struct {
		name    string
		op      SmartOp
		wantErr bool
	}{
		{
			name: "valid int token op",
			op: SmartOp{
				Position:  PositionToken,
				Operation: OpTokenGe,
				Value:     "6000",
				Meta:      SmartOpMeta{Type: ValueTypeInt},
			},
			wantErr: false,
		},
		{
			name: "invalid int token op",
			op: SmartOp{
				Position:  PositionToken,
				Operation: OpTokenGe,
				Value:     "abc",
				Meta:      SmartOpMeta{Type: ValueTypeInt},
			},
			wantErr: true,
		},
		{
			name: "valid bool thinking op",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "true",
				Meta:      SmartOpMeta{Type: ValueTypeBool},
			},
			wantErr: false,
		},
		{
			name: "invalid bool thinking op",
			op: SmartOp{
				Position:  PositionThinking,
				Operation: OpThinkingEnabled,
				Value:     "not_bool",
				Meta:      SmartOpMeta{Type: ValueTypeBool},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateOpValueType(&tt.op)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateOpValueType() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvaluate_AgentClaudeCode_MatchesEachKind(t *testing.T) {
	svcMain := &loadbalance.Service{Provider: "p", Model: "m-main", Weight: 1, Active: true}
	svcSub := &loadbalance.Service{Provider: "p", Model: "m-sub", Weight: 1, Active: true}
	svcCompact := &loadbalance.Service{Provider: "p", Model: "m-compact", Weight: 1, Active: true}

	router, err := NewRouter([]SmartRouting{
		{
			Description: "compact",
			Ops: []SmartOp{
				{Position: PositionAgentClaudeCode, Operation: OpAgentClaudeCodeEquals, Value: ClaudeCodeKindCompact},
			},
			Services: []*loadbalance.Service{svcCompact},
		},
		{
			Description: "subagent",
			Ops: []SmartOp{
				{Position: PositionAgentClaudeCode, Operation: OpAgentClaudeCodeEquals, Value: ClaudeCodeKindSubagent},
			},
			Services: []*loadbalance.Service{svcSub},
		},
		{
			Description: "main",
			Ops: []SmartOp{
				{Position: PositionAgentClaudeCode, Operation: OpAgentClaudeCodeEquals, Value: ClaudeCodeKindMain},
			},
			Services: []*loadbalance.Service{svcMain},
		},
	})
	require.NoError(t, err)

	cases := []struct {
		kind    string
		wantSvc string
	}{
		{ClaudeCodeKindMain, "m-main"},
		{ClaudeCodeKindSubagent, "m-sub"},
		{ClaudeCodeKindCompact, "m-compact"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			ctx := &RequestContext{ClaudeCodeRequestKind: c.kind}
			services, matched := router.EvaluateRequest(ctx)
			require.True(t, matched)
			require.Len(t, services, 1)
			require.Equal(t, c.wantSvc, services[0].Model)
		})
	}
}

func TestEvaluate_AgentClaudeCode_EmptyKindDoesNotMatch(t *testing.T) {
	svc := &loadbalance.Service{Provider: "p", Model: "m", Weight: 1, Active: true}
	router, err := NewRouter([]SmartRouting{
		{
			Description: "any kind",
			Ops: []SmartOp{
				{Position: PositionAgentClaudeCode, Operation: OpAgentClaudeCodeEquals, Value: ClaudeCodeKindMain},
			},
			Services: []*loadbalance.Service{svc},
		},
	})
	require.NoError(t, err)

	// Empty ClaudeCodeRequestKind (e.g., non-claude_code scenario) → no match.
	ctx := &RequestContext{}
	_, matched := router.EvaluateRequest(ctx)
	require.False(t, matched)
}

func TestValidateSmartOp_AgentClaudeCode(t *testing.T) {
	op := SmartOp{
		Position:  PositionAgentClaudeCode,
		Operation: OpAgentClaudeCodeEquals,
		Value:     ClaudeCodeKindSubagent,
	}
	require.NoError(t, ValidateSmartOp(&op))
}

// TestLatestUser_ToolResultDoesNotFalseMatch verifies that when the most recent
// user-role message is a tool_result (no text content), a latest_user contains
// rule does NOT match against the stale previous user text — the request must
// fall through to the default provider instead of incorrectly routing to the
// smart-routing branch.
func TestLatestUser_ToolResultDoesNotFalseMatch(t *testing.T) {
	router, err := NewRouter([]SmartRouting{
		{
			Description: "route when user says keyword",
			Ops: []SmartOp{
				{Position: PositionLatestUser, Operation: OpLatestUserContains, Value: "keyword"},
			},
			Services: []*loadbalance.Service{
				{Provider: "special", Model: "m", Weight: 1, Active: true},
			},
		},
	})
	require.NoError(t, err)

	// Simulate: user text containing "keyword", then assistant tool_use,
	// then user tool_result (no text). The smart routing must NOT match
	// because the latest user turn carries no text content.
	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-3-5-sonnet-20241022"),
		Messages: []anthropic.BetaMessageParam{
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "please search for keyword"}},
				},
			},
			{
				Role: anthropic.BetaMessageParamRoleAssistant,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "I will search now"}},
				},
			},
			{
				// tool_result user message — no text, only tool result block
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfToolResult: &anthropic.BetaToolResultBlockParam{
						ToolUseID: "toolu_01",
						Content: []anthropic.BetaToolResultBlockParamContentUnion{
							{OfText: &anthropic.BetaTextBlockParam{Text: "search results here"}},
						},
					}},
				},
			},
		},
	}

	ctx := ExtractContextFromBetaRequest(req)
	require.Equal(t, "user", ctx.LatestRole)
	require.False(t, ctx.LatestUserHasText, "tool_result user message should not set LatestUserHasText")

	_, matched := router.EvaluateRequest(ctx)
	require.False(t, matched, "should NOT match: latest user turn is tool_result, not a text message containing keyword")
}

// TestLatestUser_TextAfterToolResult verifies that after a tool_result exchange,
// a subsequent real user text message is matched correctly.
func TestLatestUser_TextAfterToolResult(t *testing.T) {
	router, err := NewRouter([]SmartRouting{
		{
			Description: "route when user says keyword",
			Ops: []SmartOp{
				{Position: PositionLatestUser, Operation: OpLatestUserContains, Value: "keyword"},
			},
			Services: []*loadbalance.Service{
				{Provider: "special", Model: "m", Weight: 1, Active: true},
			},
		},
	})
	require.NoError(t, err)

	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-3-5-sonnet-20241022"),
		Messages: []anthropic.BetaMessageParam{
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "first message without keyword"}},
				},
			},
			{
				Role: anthropic.BetaMessageParamRoleAssistant,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "response"}},
				},
			},
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "now use keyword here"}},
				},
			},
		},
	}

	ctx := ExtractContextFromBetaRequest(req)
	require.True(t, ctx.LatestUserHasText)

	_, matched := router.EvaluateRequest(ctx)
	require.True(t, matched, "should match: latest user text contains keyword")
}

// TestLatestContentType_NotBleededFromPreviousImage verifies that LatestContentType
// is set based on the current user message only, not the cumulative HasImage flag.
func TestLatestContentType_NotBleededFromPreviousImage(t *testing.T) {
	// First user message has an image, second is text-only.
	// LatestContentType should be "" (not "image") for the second message.
	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-3-5-sonnet-20241022"),
		Messages: []anthropic.BetaMessageParam{
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
						Data:      "/9j/4AAQ...",
						MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
					}),
				},
			},
			{
				Role: anthropic.BetaMessageParamRoleAssistant,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "I see an image"}},
				},
			},
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfText: &anthropic.BetaTextBlockParam{Text: "now a text-only follow-up"}},
				},
			},
		},
	}

	ctx := ExtractContextFromBetaRequest(req)
	require.True(t, ctx.HasImage, "HasImage should still be true (cumulative)")
	require.Equal(t, "", ctx.LatestContentType, "LatestContentType should be empty for the latest text-only user message")
	require.True(t, ctx.LatestUserHasText)
}

// betaText is a one-block text content slice for building test requests.
func betaText(text string) []anthropic.BetaContentBlockParamUnion {
	return []anthropic.BetaContentBlockParamUnion{
		{OfText: &anthropic.BetaTextBlockParam{Text: text}},
	}
}

func betaUser(text string) anthropic.BetaMessageParam {
	return anthropic.BetaMessageParam{
		Role:    anthropic.BetaMessageParamRoleUser,
		Content: betaText(text),
	}
}

func betaAssistant(text string) anthropic.BetaMessageParam {
	return anthropic.BetaMessageParam{
		Role:    anthropic.BetaMessageParamRoleAssistant,
		Content: betaText(text),
	}
}

func evalOne(t *testing.T, position SmartOpPosition, operation SmartOpOperation, value string, req *anthropic.BetaMessageNewParams) (bool, OpEvalResult) {
	t.Helper()
	router, err := NewRouter([]SmartRouting{{
		Description: "test rule",
		Ops:         []SmartOp{{Position: position, Operation: operation, Value: value}},
		Services:    []*loadbalance.Service{{Provider: "p", Model: "m", Weight: 1, Active: true}},
	}})
	require.NoError(t, err)
	ctx := ExtractContextFromBetaRequest(req)
	_, _, matched, trace := router.Evaluate(ctx)
	require.Len(t, trace, 1)
	require.Len(t, trace[0].Ops, 1)
	return matched, trace[0].Ops[0]
}

// TestFirstUser_MatchesFirstNotLatest pins the distinction: first_user reads
// the opening prompt, latest_user reads the final user turn. A needle that only
// appears in the first message must match first_user and not latest_user; a
// needle only in the final turn does the reverse.
func TestFirstUser_MatchesFirstNotLatest(t *testing.T) {
	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{
			betaUser("please refactor the parser"),
			betaAssistant("sure"),
			betaUser("now run the tests"),
		},
	}

	firstMatch, firstOp := evalOne(t, PositionFirstUser, OpFirstUserContains, "refactor", req)
	require.True(t, firstMatch, "first_user should match the opening prompt")
	require.Contains(t, firstOp.Actual, "refactor")

	firstMiss, _ := evalOne(t, PositionFirstUser, OpFirstUserContains, "tests", req)
	require.False(t, firstMiss, "first_user must not read the latest turn")

	latestMatch, _ := evalOne(t, PositionLatestUser, OpLatestUserContains, "tests", req)
	require.True(t, latestMatch, "latest_user matches the final user turn")

	latestMiss, _ := evalOne(t, PositionLatestUser, OpLatestUserContains, "refactor", req)
	require.False(t, latestMiss, "latest_user must not read the opening prompt")
}

// TestFirstUser_StableAcrossTurns verifies that the same first_user rule fires
// on every turn of a conversation even as the latest message changes.
func TestFirstUser_StableAcrossTurns(t *testing.T) {
	first := betaUser("please refactor the parser")
	router, err := NewRouter([]SmartRouting{{
		Description: "initial intent is refactor",
		Ops:         []SmartOp{{Position: PositionFirstUser, Operation: OpFirstUserContains, Value: "refactor"}},
		Services:    []*loadbalance.Service{{Provider: "p", Model: "m", Weight: 1, Active: true}},
	}})
	require.NoError(t, err)

	turns := [][]anthropic.BetaMessageParam{
		{first},
		{first, betaAssistant("sure"), betaUser("and the lexer too")},
		{first, betaAssistant("sure"), betaUser("add a test")},
	}
	for i, messages := range turns {
		ctx := ExtractContextFromBetaRequest(&anthropic.BetaMessageNewParams{
			Model:    anthropic.Model("claude-sonnet-5"),
			Messages: messages,
		})
		_, matched := router.EvaluateRequest(ctx)
		require.Truef(t, matched, "turn %d should still match on first_user", i)
	}
}

// TestFirstUser_MissingFirstMessageNeverMatches verifies the documented
// "no first user message" behavior: an empty history, or a history whose first
// message is not a user message, leaves FirstUserHasText false and the op never
// matches — even for an empty needle (which would otherwise substring-match "").
func TestFirstUser_MissingFirstMessageNeverMatches(t *testing.T) {
	cases := []struct {
		name     string
		messages []anthropic.BetaMessageParam
	}{
		{"empty history", nil},
		{"first message is assistant", []anthropic.BetaMessageParam{betaAssistant("no user yet")}},
		{"system-style only", []anthropic.BetaMessageParam{
			{Role: anthropic.BetaMessageParamRoleUser, Content: []anthropic.BetaContentBlockParamUnion{}},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := ExtractContextFromBetaRequest(&anthropic.BetaMessageNewParams{
				Model:    anthropic.Model("claude-sonnet-5"),
				Messages: c.messages,
			})
			require.False(t, ctx.FirstUserHasText)

			matched, op := evalOne(t, PositionFirstUser, OpFirstUserContains, "", &anthropic.BetaMessageNewParams{
				Model:    anthropic.Model("claude-sonnet-5"),
				Messages: c.messages,
			})
			require.False(t, matched, "first_user must not match without a first user message")
			require.Contains(t, op.Reason, "no first user message")
		})
	}
}

// TestFirstUser_ToolResultFirstDoesNotMatch pins the no-promotion rule: when
// history begins on a tool_result-only user message (truncation/compaction),
// first_user stays empty instead of reading a later user text message.
func TestFirstUser_ToolResultFirstDoesNotMatch(t *testing.T) {
	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{
			{
				Role: anthropic.BetaMessageParamRoleUser,
				Content: []anthropic.BetaContentBlockParamUnion{
					{OfToolResult: &anthropic.BetaToolResultBlockParam{
						ToolUseID: "toolu_01",
						Content: []anthropic.BetaToolResultBlockParamContentUnion{
							{OfText: &anthropic.BetaTextBlockParam{Text: "tool output"}},
						},
					}},
				},
			},
			betaAssistant("thanks"),
			betaUser("now refactor the parser"),
		},
	}

	ctx := ExtractContextFromBetaRequest(req)
	require.False(t, ctx.FirstUserHasText, "first user-role message is a tool_result; no text")
	require.Equal(t, "", ctx.GetFirstUserMessage())
	require.True(t, ctx.LatestUserHasText)

	matched, op := evalOne(t, PositionFirstUser, OpFirstUserContains, "refactor", req)
	require.False(t, matched, "a later user message must not be promoted to first")
	require.Contains(t, op.Reason, "no first user message")
}

// TestFirstUser_BothFirstAndLatest verifies AND semantics across the two
// positions: a rule requires the opening intent AND the current instruction.
func TestFirstUser_BothFirstAndLatest(t *testing.T) {
	router, err := NewRouter([]SmartRouting{{
		Description: "refactor session, now testing",
		Ops: []SmartOp{
			{Position: PositionFirstUser, Operation: OpFirstUserContains, Value: "refactor"},
			{Position: PositionLatestUser, Operation: OpLatestUserContains, Value: "tests"},
		},
		Services: []*loadbalance.Service{{Provider: "p", Model: "m", Weight: 1, Active: true}},
	}})
	require.NoError(t, err)

	both := ExtractContextFromBetaRequest(&anthropic.BetaMessageNewParams{
		Model:    anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{betaUser("please refactor the parser"), betaAssistant("ok"), betaUser("run the tests")},
	})
	_, matched := router.EvaluateRequest(both)
	require.True(t, matched)

	latestMiss := ExtractContextFromBetaRequest(&anthropic.BetaMessageNewParams{
		Model:    anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{betaUser("please refactor the parser"), betaAssistant("ok"), betaUser("explain it")},
	})
	_, matched = router.EvaluateRequest(latestMiss)
	require.False(t, matched, "latest op fails → rule must not match")

	firstMiss := ExtractContextFromBetaRequest(&anthropic.BetaMessageNewParams{
		Model:    anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{betaUser("please add a test"), betaAssistant("ok"), betaUser("run the tests")},
	})
	_, matched = router.EvaluateRequest(firstMiss)
	require.False(t, matched, "first op fails → rule must not match")
}

// TestFirstUser_ImageType verifies first_user's `type` op and the [image]
// text placeholder mirror latest_user's behavior.
func TestFirstUser_ImageType(t *testing.T) {
	img := anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
		Data:      "/9j/4AAQ...",
		MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
	})
	req := &anthropic.BetaMessageNewParams{
		Model: anthropic.Model("claude-sonnet-5"),
		Messages: []anthropic.BetaMessageParam{
			{Role: anthropic.BetaMessageParamRoleUser, Content: []anthropic.BetaContentBlockParamUnion{img}},
			betaAssistant("describe it"),
			betaUser("what is in the image?"),
		},
	}

	ctx := ExtractContextFromBetaRequest(req)
	require.Equal(t, "image", ctx.FirstUserContentType)
	require.True(t, ctx.FirstUserHasText)
	require.Equal(t, "[image]", ctx.GetFirstUserMessage())

	byType, _ := evalOne(t, PositionFirstUser, OpFirstUserRequestType, "image", req)
	require.True(t, byType)

	byText, _ := evalOne(t, PositionFirstUser, OpFirstUserContains, "[image]", req)
	require.True(t, byText)
}

// TestFirstUser_PersistenceRoundTrip verifies a first_user op survives the
// rule JSON round-trip used by rule storage and still validates.
func TestFirstUser_PersistenceRoundTrip(t *testing.T) {
	rule := SmartRouting{
		Description: "initial intent",
		Ops: []SmartOp{{
			UUID:      "op-first",
			Position:  PositionFirstUser,
			Operation: OpFirstUserContains,
			Value:     "refactor",
			Meta:      SmartOpMeta{Type: ValueTypeString},
		}},
		Services: []*loadbalance.Service{{Provider: "p", Model: "m", Weight: 1, Active: true}},
	}

	data, err := json.Marshal(rule)
	require.NoError(t, err)
	require.Contains(t, string(data), `"position":"first_user"`)

	var got SmartRouting
	require.NoError(t, json.Unmarshal(data, &got))
	require.Len(t, got.Ops, 1)
	require.Equal(t, PositionFirstUser, got.Ops[0].Position)
	require.Equal(t, OpFirstUserContains, got.Ops[0].Operation)
	require.Equal(t, "refactor", got.Ops[0].Value)
	require.NoError(t, ValidateSmartRouting(&got))

	// A type op is valid for first_user too.
	typeOp := SmartOp{Position: PositionFirstUser, Operation: OpFirstUserRequestType, Value: "image", Meta: SmartOpMeta{Type: ValueTypeString}}
	require.NoError(t, ValidateSmartOp(&typeOp))

	// An operation from another position is rejected for first_user.
	bad := SmartOp{Position: PositionFirstUser, Operation: OpModelGlob, Value: "x"}
	require.Error(t, ValidateSmartOp(&bad))
}
