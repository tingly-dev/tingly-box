package claude

// MessageType constants for Claude Code stream JSON
// all of these types defined in python sdk: https://platform.claude.com/docs/en/agent-sdk/python#message-types
// or TypeScript sdk: https://platform.claude.com/docs/en/agent-sdk/typescript#message-types
// type SDKMessage =
//
//	| SDKAssistantMessage
//	| SDKUserMessage
//	| SDKUserMessageReplay
//	| SDKResultMessage
//	| SDKSystemMessage
//	| SDKPartialAssistantMessage
//	| SDKCompactBoundaryMessage
//	| SDKStatusMessage
//	| SDKLocalCommandOutputMessage
//	| SDKHookStartedMessage
//	| SDKHookProgressMessage
//	| SDKHookResponseMessage
//	| SDKToolProgressMessage
//	| SDKAuthStatusMessage
//	| SDKFilesPersistedEvent
//	| SDKToolUseSummaryMessage
//	| SDKRateLimitEvent
//	| SDKPromptSuggestionMessage;
//
// Task lifecycle wire values are system-message subtypes in current Claude
// Code. Deprecated SDKTask* aliases are retained below for source compatibility.
const (
	SDKTextMessage               = "text"
	SDKSystemMessage             = "system"
	SDKAssistantMessage          = "assistant"
	SDKUserMessage               = "user"
	SDKToolUseMessage            = "tool_use"
	SDKToolResultMessage         = "tool_result"
	SDKResultMessage             = "result"
	SDKStreamEventMessage        = "stream_event"
	SDKControlRequestMessage     = "control_request"
	SDKUserMessageReplayMessage  = "user_message_replay"
	SDKPartialAssistantMessage   = "partial_assistant"
	SDKCompactBoundaryMessage    = "compact_boundary"
	SDKStatusMessage             = "status"
	SDKLocalCommandOutputMessage = "local_command_output"
	SDKHookStartedMessage        = "hook_started"
	SDKHookProgressMessage       = "hook_progress"
	SDKHookResponseMessage       = "hook_response"
	SDKToolProgressMessage       = "tool_progress"
	SDKAuthStatusMessage         = "auth_status"
	SDKFilesPersistedMessage     = "files_persisted"
	SDKToolUseSummaryMessage     = "tool_use_summary"
	// SDKRateLimitEvent is the top-level type emitted by CC v2.1+ when the
	// upstream rate-limit state changes. The old name was "rate_limit" but the
	// actual wire value observed in v2.1.157 is "rate_limit_event".
	SDKRateLimitEvent          = "rate_limit_event"
	SDKPromptSuggestionMessage = "prompt_suggestion"
	SDKPostTurnSummaryMessage  = "post_turn_summary"
)

const SDKControlPrefix = "control_"

// Execution-context metadata keys understood by the Claude transport.
const (
	ContextKeyChatID   = "chat_id"
	ContextKeyPlatform = "platform"
	ContextKeyBotUUID  = "bot_uuid"
)

// System message subtypes
const (
	SystemSubtypeInit             = "init"
	SystemSubtypeTaskStarted      = "task_started"
	SystemSubtypeTaskProgress     = "task_progress"
	SystemSubtypeTaskNotification = "task_notification"
	SystemSubtypeTaskUpdated      = "task_updated"
	// SystemSubtypeBackgroundTasksChanged carries the full set of running
	// background tasks (task_id, task_type, description) whenever it changes.
	SystemSubtypeBackgroundTasksChanged = "background_tasks_changed"
	// SystemSubtypeTaskCompleted is emitted by older Claude Code versions.
	SystemSubtypeTaskCompleted = "task_completed"
	// SystemSubtypeAPIRetry is emitted by the Claude Code CLI when an upstream
	// API call fails with a retryable error (overload, rate limit, transient
	// network) and the CLI automatically retries. Surfacing it tells the user
	// why the agent appears to stall instead of leaving a silent gap.
	SystemSubtypeAPIRetry = "api_retry"
	// SystemSubtypeRateLimit is emitted when the CLI is rate limited upstream.
	SystemSubtypeRateLimit = "rate_limit"
	// SystemSubtypeControlRequestProgress reports progress for a
	// host-initiated control request (a side question). It belongs to no turn.
	SystemSubtypeControlRequestProgress = "control_request_progress"
)

// assistant message error
// ref: https://platform.claude.com/docs/en/agent-sdk/python#assistant-message-error
const (
	AssistantErrorAuthFailed     = "authentication_failed"
	AssistantErrorBilling        = "billing_error"
	AssistantErrorRateLimit      = "rate_limit"
	AssistantErrorInvalidRequest = "invalid_request"
	AssistantErrorServer         = "server_error"
	AssistantErrorMaxTokens      = "max_output_tokens"
	AssistantErrorUnknown        = "unknown"
)

// Control message types
const (
	ControlMsgTypeRequest  = "control_request"
	ControlMsgTypeResponse = "control_response"
	// ControlMsgTypeCancelRequest withdraws one of the host's own in-flight
	// control requests (a side question the user closed, say).
	ControlMsgTypeCancelRequest = "control_cancel_request"
)

// Control request subtypes
const (
	ControlRequestSubtypeCanUseTool = "can_use_tool"
	ControlRequestSubtypeInterrupt  = "interrupt"
	// ControlRequestSubtypeStopTask stops one background task (a
	// backgrounded Bash command or subagent) by its task_id. Not in the
	// public docs; verified against the CLI (see transport_control_test.go).
	ControlRequestSubtypeStopTask = "stop_task"
	// Verified against CLI 2.1.302 (see ref/live-control.md): both answer
	// with a success control_response and apply from the next turn.
	ControlRequestSubtypeSetModel          = "set_model"
	ControlRequestSubtypeSetPermissionMode = "set_permission_mode"
	// ControlRequestSubtypeApplyFlagSettings layers settings over the running
	// process (see agentboot.ApplySettingsRequest).
	ControlRequestSubtypeApplyFlagSettings = "apply_flag_settings"
	// ControlRequestSubtypeSideQuestion asks a one-off question with the
	// conversation's context, with no turn and no transcript entry. Verified
	// against CLI 2.1.259 (see agentboot/engine tests and .research).
	ControlRequestSubtypeSideQuestion = "side_question"
)

// Control-response subtypes
const (
	ControlResponseSubtypeSuccess = "success"
	ControlResponseSubtypeError   = "error"
)

// Terminal result subtypes
const (
	ResultSubtypeSuccess                         = "success"
	ResultSubtypeErrorMaxTurns                   = "error_max_turns"
	ResultSubtypeErrorDuringExecution            = "error_during_execution"
	ResultSubtypeErrorMaxBudgetUSD               = "error_max_budget_usd"
	ResultSubtypeErrorMaxStructuredOutputRetries = "error_max_structured_output_retries"
)

// Content block types
const (
	ContentBlockTypeText                          = "text"
	ContentBlockTypeToolUse                       = "tool_use"
	ContentBlockTypeThinking                      = "thinking"
	ContentBlockTypeRedactedThinking              = "redacted_thinking"
	ContentBlockTypeToolResult                    = "tool_result"
	ContentBlockTypeServerToolUse                 = "server_tool_use"
	ContentBlockTypeWebSearchToolResult           = "web_search_tool_result"
	ContentBlockTypeWebFetchToolResult            = "web_fetch_tool_result"
	ContentBlockTypeCodeExecutionToolResult       = "code_execution_tool_result"
	ContentBlockTypeBashCodeExecutionToolResult   = "bash_code_execution_tool_result"
	ContentBlockTypeTextEditorExecutionToolResult = "text_editor_code_execution_tool_result"
	ContentBlockTypeToolSearchToolResult          = "tool_search_tool_result"
	ContentBlockTypeContainerUpload               = "container_upload"
	ContentBlockTypeImage                         = "image"
)
