package smartrouting

// Operations is a comprehensive list of all available operations for smart routing.
// This registry defines all operations across all positions for documentation,
// UI rendering, and future API integrations.
var Operations = []SmartOp{
	// Time operations
	{
		Position:  PositionTime,
		Operation: OpTimeRange,
		Meta: SmartOpMeta{
			Description: "Current time is within a daily wall-clock interval [start, end) in a timezone (minute granularity)",
			Type:        ValueTypeTimeRange,
		},
	},

	// Model operations
	{
		Position:  PositionModel,
		Operation: OpModelContains,
		Meta: SmartOpMeta{
			Description: "Model name contains the value",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionModel,
		Operation: OpModelGlob,
		Meta: SmartOpMeta{
			Description: "Model name matches glob pattern",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionModel,
		Operation: OpModelEquals,
		Meta: SmartOpMeta{
			Description: "Model name equals the value",
			Type:        ValueTypeString,
		},
	},

	// Thinking operations
	{
		Position:  PositionThinking,
		Operation: OpThinkingEnabled,
		Meta: SmartOpMeta{
			Description: "Thinking mode is enabled",
			Type:        ValueTypeBool,
		},
	},
	{
		Position:  PositionThinking,
		Operation: OpThinkingDisabled,
		Meta: SmartOpMeta{
			Description: "Thinking mode is disabled",
			Type:        ValueTypeBool,
		},
	},

	// Context system message operations
	{
		Position:  PositionContextSystem,
		Operation: OpContextSystemContains,
		Meta: SmartOpMeta{
			Description: "Any system messages contain the value",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionContextSystem,
		Operation: OpContextSystemRegex,
		Meta: SmartOpMeta{
			Description: "Any system messages match regex pattern",
			Type:        ValueTypeString,
		},
	},

	// Context user message operations
	{
		Position:  PositionContextUser,
		Operation: OpContextUserContains,
		Meta: SmartOpMeta{
			Description: "Any user messages contain the value",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionContextUser,
		Operation: OpContextUserRegex,
		Meta: SmartOpMeta{
			Description: "Combined user messages match regex pattern",
			Type:        ValueTypeString,
		},
	},

	// Latest user message operations
	{
		Position:  PositionLatestUser,
		Operation: OpLatestUserContains,
		Meta: SmartOpMeta{
			Description: "Latest user message contains the value",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionLatestUser,
		Operation: OpLatestUserRequestType,
		Meta: SmartOpMeta{
			Description: "Latest user message content type (e.g., 'image')",
			Type:        ValueTypeString,
		},
	},

	// First user message operations
	{
		Position:  PositionFirstUser,
		Operation: OpFirstUserContains,
		Meta: SmartOpMeta{
			Description: "First user message (initial prompt in the provided history) contains the value",
			Type:        ValueTypeString,
		},
	},
	{
		Position:  PositionFirstUser,
		Operation: OpFirstUserRequestType,
		Meta: SmartOpMeta{
			Description: "First user message content type (e.g., 'image')",
			Type:        ValueTypeString,
		},
	},

	// Token operations
	{
		Position:  PositionToken,
		Operation: OpTokenGe,
		Meta: SmartOpMeta{
			Description: "Token count greater than or equal to value",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionToken,
		Operation: OpTokenGt,
		Meta: SmartOpMeta{
			Description: "Token count greater than value",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionToken,
		Operation: OpTokenLe,
		Meta: SmartOpMeta{
			Description: "Token count less than or equal to value",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionToken,
		Operation: OpTokenLt,
		Meta: SmartOpMeta{
			Description: "Token count less than value",
			Type:        ValueTypeInt,
		},
	},

	// Service TTFT operations
	{
		Position:  PositionServiceTTFT,
		Operation: OpServiceTTFTAvgLe,
		Meta: SmartOpMeta{
			Description: "Min avg TTFT across services <= value (ms)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceTTFT,
		Operation: OpServiceTTFTAvgGe,
		Meta: SmartOpMeta{
			Description: "Avg TTFT mean across services >= value (ms)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceTTFT,
		Operation: OpServiceTTFTMaxLe,
		Meta: SmartOpMeta{
			Description: "Min P99 TTFT across services <= value (ms)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceTTFT,
		Operation: OpServiceTTFTMaxGe,
		Meta: SmartOpMeta{
			Description: "Avg P99 TTFT across services >= value (ms)",
			Type:        ValueTypeInt,
		},
	},

	// Agent (Claude Code) request kind operations
	{
		Position:  PositionAgentClaudeCode,
		Operation: OpAgentClaudeCodeEquals,
		Meta: SmartOpMeta{
			Description: "Claude Code request kind equals the value ('main', 'subagent', 'compact')",
			Type:        ValueTypeString,
		},
	},

	// Service capacity operations (seat utilization %)
	{
		Position:  PositionServiceCapacity,
		Operation: OpServiceCapacityUtilLe,
		Meta: SmartOpMeta{
			Description: "Avg seat utilization across services <= value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceCapacity,
		Operation: OpServiceCapacityUtilGe,
		Meta: SmartOpMeta{
			Description: "Avg seat utilization across services >= value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceCapacity,
		Operation: OpServiceCapacityUtilLt,
		Meta: SmartOpMeta{
			Description: "Avg seat utilization across services < value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceCapacity,
		Operation: OpServiceCapacityUtilGt,
		Meta: SmartOpMeta{
			Description: "Avg seat utilization across services > value (%)",
			Type:        ValueTypeInt,
		},
	},

	// Service quota operations (cached upstream provider usage %)
	{
		Position:  PositionServiceQuota,
		Operation: OpServiceQuotaPctLe,
		Meta: SmartOpMeta{
			Description: "Tightest quota used across services' providers <= value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceQuota,
		Operation: OpServiceQuotaPctGe,
		Meta: SmartOpMeta{
			Description: "Tightest quota used across services' providers >= value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceQuota,
		Operation: OpServiceQuotaPctLt,
		Meta: SmartOpMeta{
			Description: "Tightest quota used across services' providers < value (%)",
			Type:        ValueTypeInt,
		},
	},
	{
		Position:  PositionServiceQuota,
		Operation: OpServiceQuotaPctGt,
		Meta: SmartOpMeta{
			Description: "Tightest quota used across services' providers > value (%)",
			Type:        ValueTypeInt,
		},
	},

	// Service concurrency operations (in-flight / max_concurrent %, see routing limits)
	{Position: PositionServiceConcurrency, Operation: OpServiceConcurrencyUtilLe, Meta: SmartOpMeta{Description: "Tightest in-flight/concurrency-cap ratio across services <= value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceConcurrency, Operation: OpServiceConcurrencyUtilGe, Meta: SmartOpMeta{Description: "Tightest in-flight/concurrency-cap ratio across services >= value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceConcurrency, Operation: OpServiceConcurrencyUtilLt, Meta: SmartOpMeta{Description: "Tightest in-flight/concurrency-cap ratio across services < value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceConcurrency, Operation: OpServiceConcurrencyUtilGt, Meta: SmartOpMeta{Description: "Tightest in-flight/concurrency-cap ratio across services > value (%)", Type: ValueTypeInt}},

	// Service usage operations (request/token budget per window, %, see routing limits)
	{Position: PositionServiceUsage, Operation: OpServiceUsagePctLe, Meta: SmartOpMeta{Description: "Tightest usage-window consumption across services <= value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceUsage, Operation: OpServiceUsagePctGe, Meta: SmartOpMeta{Description: "Tightest usage-window consumption across services >= value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceUsage, Operation: OpServiceUsagePctLt, Meta: SmartOpMeta{Description: "Tightest usage-window consumption across services < value (%)", Type: ValueTypeInt}},
	{Position: PositionServiceUsage, Operation: OpServiceUsagePctGt, Meta: SmartOpMeta{Description: "Tightest usage-window consumption across services > value (%)", Type: ValueTypeInt}},
}

const (
	PositionModel              SmartOpPosition = "model"               // Request model name
	PositionThinking           SmartOpPosition = "thinking"            // Thinking mode enabled
	PositionContextSystem      SmartOpPosition = "context_system"      // System message content in context
	PositionContextUser        SmartOpPosition = "context_user"        // User message content in context
	PositionLatestUser         SmartOpPosition = "latest_user"         // Latest user message
	PositionFirstUser          SmartOpPosition = "first_user"          // First user message (initial prompt in the provided history)
	PositionToken              SmartOpPosition = "token"               // Token count
	PositionServiceTTFT        SmartOpPosition = "service_ttft"        // Service TTFT characteristics
	PositionServiceCapacity    SmartOpPosition = "service_capacity"    // Service seat capacity (affinity utilization)
	PositionServiceQuota       SmartOpPosition = "service_quota"       // Upstream provider quota usage (%)
	PositionServiceConcurrency SmartOpPosition = "service_concurrency" // In-flight requests vs the concurrency cap (%)
	PositionServiceUsage       SmartOpPosition = "service_usage"       // Request/token window usage vs its budget (%)
	PositionAgentClaudeCode    SmartOpPosition = "agent.claude_code"   // Claude Code agent request kind (main / subagent / compact)
	PositionTime               SmartOpPosition = "time"                // Current time in a configured timezone
)

const (
	// Time operations
	OpTimeRange SmartOpOperation = "time_range" // Daily wall-clock interval

	// Model operations
	OpModelContains SmartOpOperation = "contains" // Model name contains the value
	OpModelGlob     SmartOpOperation = "glob"     // Model name matches glob pattern
	OpModelEquals   SmartOpOperation = "equals"   // Model name equals the value

	// Thinking operations
	OpThinkingEnabled  SmartOpOperation = "enabled"  // Thinking mode is enabled
	OpThinkingDisabled SmartOpOperation = "disabled" // Thinking mode is disabled

	// Context system message operations
	OpContextSystemContains SmartOpOperation = "contains" // Any system messages contain the value
	OpContextSystemRegex    SmartOpOperation = "regex"    // Any system messages match regex pattern

	// Context user message operations
	OpContextUserContains SmartOpOperation = "contains" // Any user messages contain the value
	OpContextUserRegex    SmartOpOperation = "regex"    // Combined user messages match regex pattern

	// Latest user message operations
	OpLatestUserContains    SmartOpOperation = "contains" // Latest user message contains the value
	OpLatestUserRequestType SmartOpOperation = "type"     // Latest user message content type

	// First user message operations
	OpFirstUserContains    SmartOpOperation = "contains" // First user message contains the value
	OpFirstUserRequestType SmartOpOperation = "type"     // First user message content type

	// Token operations
	OpTokenGe SmartOpOperation = "ge" // Token count greater than or equal to value
	OpTokenGt SmartOpOperation = "gt" // Token count greater than value
	OpTokenLe SmartOpOperation = "le" // Token count less than or equal to value
	OpTokenLt SmartOpOperation = "lt" // Token count less than value

	// Service TTFT operations
	OpServiceTTFTAvgLe SmartOpOperation = "avg_le" // Min avg TTFT across services <= value (ms)
	OpServiceTTFTAvgGe SmartOpOperation = "avg_ge" // Avg TTFT mean across services >= value (ms)
	OpServiceTTFTMaxLe SmartOpOperation = "max_le" // Min P99 TTFT across services <= value (ms)
	OpServiceTTFTMaxGe SmartOpOperation = "max_ge" // Avg P99 TTFT across services >= value (ms)

	// Service capacity operations (seat utilization %)
	OpServiceCapacityUtilLe SmartOpOperation = "util_le" // Avg seat utilization <= value (%)
	OpServiceCapacityUtilGe SmartOpOperation = "util_ge" // Avg seat utilization >= value (%)
	OpServiceCapacityUtilLt SmartOpOperation = "util_lt" // Avg seat utilization < value (%)
	OpServiceCapacityUtilGt SmartOpOperation = "util_gt" // Avg seat utilization > value (%)

	// Service quota operations (cached upstream provider usage %, see ai/quota)
	OpServiceQuotaPctLe SmartOpOperation = "pct_le" // Tightest quota used% <= value (%)
	OpServiceQuotaPctGe SmartOpOperation = "pct_ge" // Tightest quota used% >= value (%)
	OpServiceQuotaPctLt SmartOpOperation = "pct_lt" // Tightest quota used% < value (%)
	OpServiceQuotaPctGt SmartOpOperation = "pct_gt" // Tightest quota used% > value (%)

	// Service concurrency / usage operations (see .design/routing-limits.md)
	OpServiceConcurrencyUtilLe SmartOpOperation = "util_le"
	OpServiceConcurrencyUtilGe SmartOpOperation = "util_ge"
	OpServiceConcurrencyUtilLt SmartOpOperation = "util_lt"
	OpServiceConcurrencyUtilGt SmartOpOperation = "util_gt"
	OpServiceUsagePctLe        SmartOpOperation = "pct_le"
	OpServiceUsagePctGe        SmartOpOperation = "pct_ge"
	OpServiceUsagePctLt        SmartOpOperation = "pct_lt"
	OpServiceUsagePctGt        SmartOpOperation = "pct_gt"

	// Agent (Claude Code) request kind operations
	OpAgentClaudeCodeEquals SmartOpOperation = "equals" // Claude Code request kind equals the value
)
