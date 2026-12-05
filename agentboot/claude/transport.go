package claude

import (
	"errors"
	"maps"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// Transport implements [agentboot.AgentTransport] for the Claude Code CLI.
//
// It is pure: it parses protocol.Event values into classifications and
// accumulated messages, and encodes control responses into the wire shape
// Claude expects on stdin. It performs no IO and owns no goroutines; the
// runner drives the lifecycle.
type Transport struct {
	accumulator *MessageAccumulator
	compact     compactTracker
	execCtx     executionContext
}

// executionContext holds caller-supplied routing metadata so that permission
// and ask requests can be annotated with chat_id / platform / bot_uuid.
type executionContext struct {
	sessionID string
	chatID    string
	platform  string
	botUUID   string
}

// NewTransport creates a new Claude Transport.
func NewTransport() *Transport {
	return &Transport{
		accumulator: NewMessageAccumulator(),
	}
}

// SetExecutionContext injects routing metadata before an execution begins.
// Implements [agentboot.AgentTransport].
func (t *Transport) SetExecutionContext(context agentboot.ExecutionContext) {
	t.execCtx = executionContext{
		sessionID: context.SessionID,
		chatID:    context.Metadata[ContextKeyChatID],
		platform:  context.Metadata[ContextKeyPlatform],
		botUUID:   context.Metadata[ContextKeyBotUUID],
	}
}

// Classify reports the kind of event and, for control events, the parsed
// StreamEvent ready to emit on the handle. Implements [agentboot.AgentTransport].
func (t *Transport) Classify(ev protocol.Event) (agentboot.EventKind, agentboot.StreamEvent) {
	if strings.HasPrefix(ev.Type, SDKControlPrefix) {
		parsed, err := t.parseControlRequest(ev)
		if err != nil {
			logrus.WithError(err).Warn("claude transport: parse control request")
			return agentboot.EventKindIgnore, nil
		}
		if parsed == nil {
			return agentboot.EventKindIgnore, nil
		}
		return agentboot.EventKindControl, parsed
	}

	if ev.Type == SDKResultMessage {
		if isError, _ := ev.Data["is_error"].(bool); isError {
			return agentboot.EventKindTerminalError, nil
		}
		return agentboot.EventKindTerminalSuccess, nil
	}

	return agentboot.EventKindMessage, nil
}

// AccumulateMessage feeds the event to the per-agent accumulator and returns
// 0+ rich claude.Message values for the runner to wrap as MessageEvents.
// Implements [agentboot.AgentTransport].
func (t *Transport) AccumulateMessage(ev protocol.Event) []any {
	out := t.compact.observe(ev)
	msgs, _, _ := t.accumulator.AddEvent(ev)
	for _, m := range msgs {
		out = append(out, m)
	}
	return out
}

// EncodeControlResponse converts a [agentboot.ControlResponse] into the wire
// payload Claude expects on stdin. Implements [agentboot.AgentTransport].
func (t *Transport) EncodeControlResponse(reqID string, resp agentboot.ControlResponse, originalInput map[string]any) any {
	switch r := resp.(type) {
	case agentboot.ApprovalResponse:
		return t.buildPermissionResponse(reqID, r, originalInput)
	case agentboot.AskResponse:
		return t.buildAskResponse(reqID, r)
	default:
		logrus.Warnf("claude transport: unknown ControlResponse type %T", resp)
		return nil
	}
}

// EncodeUserMessage converts a plain-text user turn into the wire payload
// Claude expects on stdin. Implements [agentboot.AgentTransport]. Mirrors
// [StreamPromptBuilder.AddUserMessage]'s shape.
func (t *Transport) EncodeUserMessage(prompt string) any {
	return map[string]any{
		"type": SDKUserMessage,
		"message": map[string]any{
			"role":    "user",
			"content": prompt,
		},
	}
}

// EncodeUserContent converts a user turn carrying content blocks (text and
// images) into the wire payload Claude expects on stdin. Implements
// [agentboot.ContentEncoder].
func (t *Transport) EncodeUserContent(prompt string, content []agentboot.ContentBlock) any {
	return map[string]any{
		"type": SDKUserMessage,
		"message": map[string]any{
			"role":    "user",
			"content": wireContent(prompt, content),
		},
	}
}

// EncodeMidTurnMessage is the same user message as a turn's own: Claude Code
// reads stdin during a turn and adds what it finds to its next model request
// (observed, agentboot/claude/ref/live-control.md). Implements
// [agentboot.MidTurnInputEncoder].
func (t *Transport) EncodeMidTurnMessage(prompt string) any { return t.EncodeUserMessage(prompt) }

// EncodeControlRequest converts a host-initiated request into Claude's
// control_request wire shape. Implements [agentboot.ControlRequestEncoder].
// Both requests are acknowledged with a control_response the transport
// ignores; their effect arrives as ordinary events (the interrupted turn's
// error result, the task's "stopped" task_notification).
func (t *Transport) EncodeControlRequest(reqID string, req agentboot.ControlRequest) any {
	var body map[string]any
	switch r := req.(type) {
	case agentboot.InterruptRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeInterrupt}
	case agentboot.StopTaskRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeStopTask, "task_id": r.TaskID}
	case agentboot.SetModelRequest:
		model := r.Model
		if model == "" {
			model = "default"
		}
		body = map[string]any{"subtype": ControlRequestSubtypeSetModel, "model": model}
	case agentboot.SetPermissionModeRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeSetPermissionMode, "mode": r.Mode}
	case agentboot.ApplySettingsRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeApplyFlagSettings, "settings": r.Settings}
	case agentboot.ContextUsageRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeGetContextUsage}
	case agentboot.SideQuestionRequest:
		body = map[string]any{"subtype": ControlRequestSubtypeSideQuestion, "question": r.Question}
	default:
		return nil
	}
	return map[string]any{"type": ControlMsgTypeRequest, "request_id": reqID, "request": body}
}

// EncodeControlCancelRequest withdraws one of the host's own control
// requests. It implements [agentboot.ControlCancelRequestEncoder].
func (t *Transport) EncodeControlCancelRequest(reqID string) any {
	return map[string]any{"type": ControlMsgTypeCancelRequest, "request_id": reqID}
}

// DecodeSideQuestion reads a side question's answer body. It implements
// [agentboot.SideQuestionReader].
func (t *Transport) DecodeSideQuestion(body map[string]any) (agentboot.SideQuestionAnswer, error) {
	text, ok := body["response"].(string)
	if !ok {
		return agentboot.SideQuestionAnswer{}, errors.New("claude: side_question answer has no response")
	}
	synthetic, _ := body["synthetic"].(bool)
	return agentboot.SideQuestionAnswer{Response: text, Synthetic: synthetic}, nil
}

// DecodeControlResponse recognizes Claude's answer to a host-initiated
// control request. Implements [agentboot.ControlResponseDecoder].
func (t *Transport) DecodeControlResponse(ev protocol.Event) (string, error, bool) {
	if ev.Type != ControlMsgTypeResponse {
		return "", nil, false
	}
	resp, _ := ev.Data["response"].(map[string]any)
	reqID, _ := resp["request_id"].(string)
	if reqID == "" {
		return "", nil, false
	}
	if sub, _ := resp["subtype"].(string); sub == ControlResponseSubtypeError {
		msg, _ := resp["error"].(string)
		return reqID, &agentboot.ControlRejectedError{Message: msg}, true
	}
	return reqID, nil, true
}

// IsControlProgress reports progress of a host-initiated control request. It
// implements [agentboot.ControlProgressDetector].
func (t *Transport) IsControlProgress(ev protocol.Event) bool {
	if ev.Type != SDKSystemMessage {
		return false
	}
	subtype, _ := ev.Data["subtype"].(string)
	return subtype == SystemSubtypeControlRequestProgress
}

// IsTurnStart reports whether ev opens a turn: in stream-json mode Claude
// Code begins every turn, including one it starts itself after a
// background task finishes, with a system/init message. Implements
// [agentboot.TurnStartDetector].
func (t *Transport) IsTurnStart(ev protocol.Event) bool {
	subtype, _ := ev.Data["subtype"].(string)
	return ev.Type == SDKSystemMessage && subtype == SystemSubtypeInit
}

// --- internal: control-event parsing ----------------------------------------

// parseControlRequest dispatches on the request subtype to produce either an
// ApprovalRequestEvent or AskRequestEvent. Returns (nil, nil) for subtypes
// the transport does not understand.
func (t *Transport) parseControlRequest(ev protocol.Event) (agentboot.StreamEvent, error) {
	controlData, ok := ev.Data["request"].(map[string]interface{})
	if !ok {
		return nil, nil
	}
	subtype, _ := controlData["subtype"].(string)
	requestID := getString(ev.Data, "request_id")

	switch subtype {
	case ControlRequestSubtypeCanUseTool:
		toolName, _ := controlData["tool_name"].(string)
		input, _ := controlData["input"].(map[string]any)

		if toolName == "AskUserQuestion" {
			toolUseID, _ := controlData["tool_use_id"].(string)
			return agentboot.AskRequestEvent{
				ID:        requestID,
				AgentType: agentboot.AgentTypeClaude,
				Type:      ContentBlockTypeToolUse,
				ToolName:  toolName,
				Input:     input,
				CallID:    toolUseID,
				SessionID: t.execCtx.sessionID,
				ChatID:    t.execCtx.chatID,
				Platform:  t.execCtx.platform,
				BotUUID:   t.execCtx.botUUID,
			}, nil
		}

		stamped := input
		if stamped == nil {
			stamped = make(map[string]any)
		} else {
			cp := make(map[string]any, len(stamped)+2)
			maps.Copy(cp, stamped)
			stamped = cp
		}
		if t.execCtx.chatID != "" {
			stamped["_chat_id"] = t.execCtx.chatID
		}
		if t.execCtx.platform != "" {
			stamped["_platform"] = t.execCtx.platform
		}

		return agentboot.ApprovalRequestEvent{
			ID:        requestID,
			AgentType: agentboot.AgentTypeClaude,
			ToolName:  toolName,
			Input:     stamped,
			Reason:    decisionReason(controlData),
			SessionID: t.execCtx.sessionID,
			ChatID:    t.execCtx.chatID,
			Platform:  t.execCtx.platform,
			BotUUID:   t.execCtx.botUUID,
		}, nil

	default:
		logrus.Warnf("claude transport: unsupported control subtype %q", subtype)
		return nil, nil
	}
}

// decisionReason is why Claude Code asks about a tool call, as far as it says:
// the classifier's own words when auto mode gives a call back to the user, or
// the kind of rule that matched. Empty when it just asks (the mode requires
// it).
func decisionReason(req map[string]any) string {
	if reason, _ := req["decision_reason"].(string); strings.TrimSpace(reason) != "" {
		return strings.TrimSpace(reason)
	}
	switch kind, _ := req["decision_reason_type"].(string); kind {
	case "":
		return ""
	case "rule":
		return "matched an ask rule in the permission settings"
	default:
		return kind
	}
}

// --- internal: control-response builders ------------------------------------

func (t *Transport) buildAskResponse(requestID string, result agentboot.AskResponse) map[string]any {
	innerResponse := map[string]interface{}{"request_id": requestID}

	if result.Approved {
		innerResponse["subtype"] = ControlResponseSubtypeSuccess
		if result.UpdatedInput != nil {
			innerResponse["response"] = map[string]interface{}{
				"behavior":     "allow",
				"updatedInput": result.UpdatedInput,
			}
		} else {
			innerResponse["response"] = map[string]interface{}{"behavior": "allow"}
		}
	} else {
		innerResponse["subtype"] = ControlResponseSubtypeError
		reason := result.Reason
		if reason == "" {
			reason = "User denied this request"
		}
		innerResponse["error"] = reason
	}

	return map[string]any{
		"request_id": requestID,
		"type":       ControlMsgTypeResponse,
		"response":   innerResponse,
	}
}

func (t *Transport) buildPermissionResponse(requestID string, result agentboot.ApprovalResponse, originalInput map[string]interface{}) map[string]any {
	innerResponse := map[string]interface{}{
		"subtype":    ControlResponseSubtypeSuccess,
		"request_id": requestID,
	}

	if result.Approved {
		updatedInput := result.UpdatedInput
		if updatedInput == nil {
			updatedInput = originalInput
		}
		allow := map[string]interface{}{
			"behavior":     "allow",
			"updatedInput": updatedInput,
		}
		if len(result.AddDirectories) > 0 {
			allow["updatedPermissions"] = []map[string]any{{
				"type":        "addDirectories",
				"directories": result.AddDirectories,
				"destination": "session",
			}}
		}
		innerResponse["response"] = allow
	} else {
		message := result.Reason
		if message == "" {
			message = "User denied this request"
		}
		innerResponse["response"] = map[string]interface{}{
			"behavior": "deny",
			"message":  message,
		}
	}

	return map[string]any{
		"request_id": requestID,
		"type":       ControlMsgTypeResponse,
		"response":   innerResponse,
	}
}
