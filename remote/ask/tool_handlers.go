package ask

import (
	"fmt"
	"maps"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/remote/interaction"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// AskUserQuestionHandler handles the AskUserQuestion tool which presents
// multiple choice questions to the user
type AskUserQuestionHandler struct{}

// NewAskUserQuestionHandler creates a new AskUserQuestionHandler
func NewAskUserQuestionHandler() *AskUserQuestionHandler {
	return &AskUserQuestionHandler{}
}

// CanHandle returns true for AskUserQuestion tool
func (h *AskUserQuestionHandler) CanHandle(toolName string, input map[string]interface{}) bool {
	return toolName == "AskUserQuestion"
}

// Description returns the handler description
func (h *AskUserQuestionHandler) Description() string {
	return "Handler for AskUserQuestion tool with multi-option selection"
}

// BuildPrompt creates a prompt showing all questions and options. When
// supportsKeyboard is false, a short reply-with-the-number instruction goes
// first, right after the header — not appended after the question list — so
// it survives a chat client's notification-preview truncation (which
// typically shows only a message's opening line); the trailing
// "click a button" hint (meaningless with no keyboard) is replaced with
// usage guidance for a typed reply instead.
func (h *AskUserQuestionHandler) BuildPrompt(req Request, supportsKeyboard bool) string {
	var text strings.Builder

	text.WriteString(msgcat.Text(msgcat.KeyPromptQuestionHeader))
	if !supportsKeyboard {
		text.WriteString(msgcat.Text(msgcat.KeyPromptReplyNumberHint))
	}
	text.WriteString("\n")

	questions := NormalizeQuestions(req.Input["questions"])
	if len(questions) == 0 {
		text.WriteString(msgcat.Text(msgcat.KeyPromptNoQuestions))
		logrus.WithFields(map[string]interface{}{
			"questions_type": fmt.Sprintf("%T", req.Input["questions"]),
		}).Debug("BuildPrompt: questions parsing result")
		return text.String()
	}

	for i, question := range questions {
		questionText, _ := question["question"].(string)
		header, _ := question["header"].(string)

		if header != "" {
			text.WriteString(msgcat.Text(msgcat.KeyPromptQuestionHeaderLine, header))
		}
		text.WriteString(msgcat.Text(msgcat.KeyPromptQuestionLine, i+1, questionText))

		// Show options with clear mapping to buttons
		options := NormalizeOptions(question["options"])
		if len(options) > 0 {
			text.WriteString(msgcat.Text(msgcat.KeyPromptOptionsHeader))
			for j, option := range options {
				label, _ := option["label"].(string)
				desc, _ := option["description"].(string)
				// Format to match button labels (Option 1, Option 2, etc.)
				if desc != "" {
					text.WriteString(msgcat.Text(msgcat.KeyPromptOptionWithDesc, j+1, label, desc))
				} else {
					text.WriteString(msgcat.Text(msgcat.KeyPromptOption, j+1, label))
				}
			}
		}

		text.WriteString("\n")
	}

	text.WriteString(msgcat.Text(msgcat.KeyPromptSeparator))
	switch {
	case supportsKeyboard:
		text.WriteString(msgcat.Text(msgcat.KeyPromptClickButton))
	case len(questions) > 1:
		text.WriteString(msgcat.Text(msgcat.KeyPromptReplyOrder))
	default:
		text.WriteString(msgcat.Text(msgcat.KeyPromptReplyNumber))
	}

	return text.String()
}

// ParseResponse parses the user's selection into the answers format
func (h *AskUserQuestionHandler) ParseResponse(req Request, response Response) (Result, error) {
	questions := NormalizeQuestions(req.Input["questions"])
	if len(questions) == 0 {
		return Result{
			ID:       req.ID,
			Approved: false,
			Reason:   "No questions in request",
		}, nil
	}

	// Parse the selection
	answers := make(map[string]interface{})

	// Handle selection by index or label
	selection := strings.TrimSpace(response.Data)
	if selection == "" {
		return Result{
			ID:       req.ID,
			Approved: false,
			Reason:   "No selection provided",
		}, nil
	}

	if len(questions) > 1 {
		// Multi-question fallback: BuildPrompt tells the user to reply with
		// one answer per question in order (e.g. "1 2 1"), so tokens map
		// positionally to questions.
		tokens := strings.Fields(selection)
		for i, question := range questions {
			if i >= len(tokens) {
				break
			}
			h.applySelection(question, tokens[i], answers)
		}
	} else {
		// Single question: the whole input is the selection (also covers
		// button-click callbacks, which pass a bare index/label).
		h.applySelection(questions[0], selection, answers)
	}

	// Build updated input with answers
	updatedInput := make(map[string]interface{})
	maps.Copy(updatedInput, req.Input)
	updatedInput["answers"] = answers

	return Result{
		ID:           req.ID,
		Approved:     true,
		UpdatedInput: updatedInput,
		Reason:       "User selected option",
	}, nil
}

// applySelection parses a single token against one question's options and,
// on a match, records the answer under that question's text.
func (h *AskUserQuestionHandler) applySelection(question map[string]any, token string, answers map[string]interface{}) {
	questionText, _ := question["question"].(string)
	options := NormalizeOptions(question["options"])
	if len(options) == 0 {
		return
	}

	selectedIndex, selectedLabel := h.parseSelection(token, options)
	if selectedIndex >= 0 && selectedIndex < len(options) {
		if label, ok := options[selectedIndex]["label"].(string); ok {
			answers[questionText] = label
		}
	} else if selectedLabel != "" {
		// User typed the label directly
		answers[questionText] = selectedLabel
	}
}

// parseSelection attempts to parse the user's selection
// Returns (index, label) - if index is -1, label contains the raw input
// selection can be:
//   - 1-based number (user types "1" for the option BuildPrompt labeled
//     "Option 1") — the only case this function actually sees: a button
//     click resolves its index straight from the callback payload
//     (prompt_reply.go's "option" case) and never reaches ParseResponse.
//   - 0-based index, kept as a fallback for any other caller that means it
//     that way — tried second so it can't shadow the 1-based reading above
//     (e.g. "1" with 2 options must mean Option 1, not index 1)
//   - label text (exact or case-insensitive match)
func (h *AskUserQuestionHandler) parseSelection(selection string, options []map[string]any) (int, string) {
	// Try to parse as number
	var index int
	if _, err := fmt.Sscanf(selection, "%d", &index); err == nil {
		if oneBased := index - 1; oneBased >= 0 && oneBased < len(options) {
			return oneBased, ""
		}
		if index >= 0 && index < len(options) {
			return index, ""
		}
	}

	// Try to match by label (case-insensitive)
	selectionLower := strings.ToLower(selection)
	for i, option := range options {
		if label, ok := option["label"].(string); ok {
			if strings.ToLower(label) == selectionLower {
				return i, ""
			}
		}
	}

	// Return the raw input as label
	return -1, selection
}

// DefaultToolHandler is the fallback handler for tools without specific handlers
type DefaultToolHandler struct{}

// NewDefaultToolHandler creates a new DefaultToolHandler
func NewDefaultToolHandler() *DefaultToolHandler {
	return &DefaultToolHandler{}
}

// CanHandle returns true for all tools (acts as fallback)
func (h *DefaultToolHandler) CanHandle(toolName string, input map[string]interface{}) bool {
	// Don't handle tools that have specific handlers
	// This acts as a fallback only
	return toolName != "AskUserQuestion"
}

// Description returns the handler description
func (h *DefaultToolHandler) Description() string {
	return "Default handler for simple approve/deny decisions"
}

// BuildPrompt creates a simple permission prompt
func (h *DefaultToolHandler) BuildPrompt(req Request, supportsKeyboard bool) string {
	return BuildDefaultPrompt(req, supportsKeyboard)
}

// ParseResponse parses a simple approve/deny response
func (h *DefaultToolHandler) ParseResponse(req Request, response Response) (Result, error) {
	return ParseDefaultResponse(req, response)
}

// BuildDefaultPrompt creates the default permission prompt text. When
// supportsKeyboard is false, the reply instructions go first, right after
// the header — not appended after the tool/args detail — so they survive a
// chat client's notification-preview truncation.
func BuildDefaultPrompt(req Request, supportsKeyboard bool) string {
	text := msgcat.Text(msgcat.KeyPromptToolHeader)
	if !supportsKeyboard {
		text += "\n" + FormatPermissionInstructions()
	}
	text += msgcat.Text(msgcat.KeyPromptToolLine, req.ToolName)

	// Every argument in full: the person approving must see exactly what will
	// run, so nothing here is cut or folded. The notify scenario's hook
	// context rides along in the input but is not an argument.
	text += msgcat.Text(msgcat.KeyPromptArgsHeader)
	text += interaction.ToolInputText(req.Input, hookContextKeys...)

	if req.Reason != "" {
		text += msgcat.Text(msgcat.KeyPromptReasonLine, req.Reason)
	}

	logrus.Debugf("prompt: %s", text)
	return text
}

// hookContextKeys are what the claudecode notify scenario adds to a tool's
// input for context (parseToolInput); they are not the tool's arguments.
var hookContextKeys = []string{"_last_assistant_message", "_notification_message"}

// ParseDefaultResponse parses standard allow/deny responses
func ParseDefaultResponse(req Request, response Response) (Result, error) {
	choice, _ := interaction.ApprovalChoice(response.Data)
	switch choice {
	case interaction.ChoiceAllow:
		return Result{
			ID:           req.ID,
			Approved:     true,
			UpdatedInput: req.Input,
			Reason:       "User approved",
		}, nil
	case interaction.ChoiceAllowThread:
		return Result{
			ID:           req.ID,
			Approved:     true,
			UpdatedInput: req.Input,
			Remember:     true,
			Reason:       "User approved (always)",
		}, nil
	case interaction.ChoiceDeny:
		return Result{
			ID:       req.ID,
			Approved: false,
			Reason:   "User denied",
		}, nil
	default:
		return Result{
			ID:       req.ID,
			Approved: false,
			Reason:   "Unknown response",
		}, nil
	}
}

// PermissionOption defines a single permission response option.
// It is the single source of truth for the keyboard buttons; the words that
// answer by text belong to projects.ApprovalWords, shared with Projects.
//   - Action: callback action identifier (used in keyboard callback data);
//     the same value as the projects.Choice* constants
//   - Label: display label for both keyboard button text and text instructions
//   - Icon: emoji prefix for keyboard button
type PermissionOption struct {
	Action   string // callback action (e.g. "allow", "deny", "always")
	Label    string // display label (e.g. "Allow")
	Icon     string // emoji for keyboard button (e.g. "✅")
	Approved bool
	Remember bool
}

// PermissionOptions is the list of permission response options.
// Modify this slice to change display text and keyboard buttons for all platforms.
var PermissionOptions = []PermissionOption{
	{Action: interaction.ChoiceAllow, Label: msgcat.Text(msgcat.KeyPromptPermissionAllow), Icon: "✅", Approved: true, Remember: false},
	{Action: interaction.ChoiceDeny, Label: msgcat.Text(msgcat.KeyPromptPermissionDeny), Icon: "❌", Approved: false, Remember: false},
	{Action: interaction.ChoiceAllowThread, Label: msgcat.Text(msgcat.KeyPromptPermissionAllowAlways), Icon: "🔄", Approved: true, Remember: true},
}

// FindPermissionByAction finds a PermissionOption by its callback action string.
// Returns nil if not found.
func FindPermissionByAction(action string) *PermissionOption {
	for i := range PermissionOptions {
		if PermissionOptions[i].Action == action {
			return &PermissionOptions[i]
		}
	}
	return nil
}

// ParseTextResponse parses user text input as a permission response
// Returns: (approved, remember, isValid)
func ParseTextResponse(text string) (approved bool, remember bool, isValid bool) {
	choice, ok := interaction.ApprovalChoice(text)
	if !ok {
		return false, false, false
	}
	opt := FindPermissionByAction(choice)
	return opt.Approved, opt.Remember, true
}

// FormatPermissionInstructions returns formatted text instructions for text-based approval.
// Used by platforms that don't support inline keyboards.
func FormatPermissionInstructions() string {
	var b strings.Builder
	b.WriteString(msgcat.Text(msgcat.KeyPromptInstructionsHeader))
	for _, opt := range PermissionOptions {
		// Format: • `y` | `yes` - Allow (the first two words; more are accepted)
		words := interaction.ApprovalWords(opt.Action)
		b.WriteString(msgcat.Text(msgcat.KeyPromptInstructionLine, words[0], words[1], opt.Label))
	}
	return b.String()
}
