// Package enginetest is a scripted stand-in for Claude Code, for testing a
// host of agentboot/engine without spawning the CLI. Each turn the engine
// runs calls the test's script with a Turn, which emits what the CLI would
// (text, approval requests, questions) and blocks where the CLI would.
//
// It drives one-shot turns only: build the engine without a pool.
package enginetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
)

// Agent is a scripted agentboot.Agent.
type Agent struct {
	// Script runs one turn. Returning nil completes the turn; an error
	// fails it.
	Script func(t *Turn) error

	mu    sync.Mutex
	turns []agentboot.ExecutionOptions
	n     atomic.Int64
}

// Service returns an AgentService whose Claude agent is a.
func (a *Agent) Service() *agentboot.AgentService {
	svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
	if err != nil {
		panic(fmt.Sprintf("enginetest: NewAgentService: %v", err))
	}
	svc.RegisterAgent(agentboot.AgentTypeClaude, a)
	return svc
}

// CompactPrompt makes the agent compactable: Engine.Compact runs a turn whose
// prompt starts with "/compact", and the script answers it with Compacted or
// CompactRefused.
func (a *Agent) CompactPrompt(instructions string) string {
	return (&claude.Agent{}).CompactPrompt(instructions)
}

// NewTranscript records the script's turns as the Claude agent records Claude
// Code's: the script emits Claude messages (agentboot.Transcriber).
func (a *Agent) NewTranscript() agentboot.Transcript { return claude.NewTranscript() }

// Support reports what Claude Code supports, the agent this stands in for;
// the script can send prompt suggestions (Turn.Suggest).
func (a *Agent) Support(context.Context) agentboot.Support {
	s := agentboot.AgentCapabilities(a, agentboot.TransportSupport(claude.NewTransport()))
	return s.WithEvent(agentboot.EventPromptSuggestion)
}

// RenderSessionConfig writes session configs as Claude Code's settings files,
// the agent this stands in for.
func (a *Agent) RenderSessionConfig(c agentboot.SessionConfig) ([]byte, error) {
	return (&claude.Agent{}).RenderSessionConfig(c)
}

// Launches returns the options of every turn started so far, in order.
func (a *Agent) Launches() []agentboot.ExecutionOptions {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]agentboot.ExecutionOptions(nil), a.turns...)
}

func (a *Agent) Type() agentboot.AgentType { return agentboot.AgentTypeClaude }
func (a *Agent) IsAvailable() bool         { return true }

// Execute runs one turn of the script.
func (a *Agent) Execute(ctx context.Context, prompt string, opts agentboot.ExecutionOptions) (agentboot.ExecutionHandle, error) {
	a.mu.Lock()
	a.turns = append(a.turns, opts)
	a.mu.Unlock()
	t := &Turn{
		Ctx: ctx, Prompt: prompt, Opts: opts,
		agent:  a,
		events: make(chan agentboot.StreamEvent, 16),
		resp:   make(chan agentboot.ControlResponse, 1),
		done:   make(chan struct{}),
	}
	if opts.Store != nil {
		opts.Store.SetRunning(opts.SessionID)
	}
	go func() {
		defer close(t.done)
		defer close(t.events)
		err := a.Script(t)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			t.send(&claude.ResultMessage{Type: "result", Result: t.last})
		}
		t.err = err
		if opts.Store != nil {
			if err != nil {
				opts.Store.SetFailed(opts.SessionID, err.Error())
			} else {
				opts.Store.SetCompleted(opts.SessionID, t.last)
			}
		}
	}()
	return t, nil
}

// Turn is one running turn: the script's view of the CLI.
type Turn struct {
	Ctx    context.Context
	Prompt string
	Opts   agentboot.ExecutionOptions

	agent  *Agent
	events chan agentboot.StreamEvent
	resp   chan agentboot.ControlResponse
	done   chan struct{}
	last   string
	err    error
}

// Init reports the model the session runs on, as Claude Code's init does.
func (t *Turn) Init(model string) {
	t.send(&claude.SystemMessage{Type: "system", SubType: claude.SystemSubtypeInit, SessionID: t.Opts.SessionID, Raw: map[string]any{"model": model}})
}

// Say emits one assistant message with text, and the tokens the call used.
func (t *Turn) Say(text string, inputTokens, outputTokens int64) {
	t.last = text
	id := fmt.Sprintf("msg_%d", t.agent.n.Add(1))
	t.send(&claude.AssistantMessage{Type: "assistant", Message: anthropic.Message{
		ID:      id,
		Content: []anthropic.ContentBlockUnion{{Type: claude.ContentBlockTypeText, Text: text}},
		Usage:   anthropic.Usage{InputTokens: inputTokens, OutputTokens: outputTokens},
	}})
}

// Suggest emits the next prompt Claude Code predicts the user will type, as
// it does after a turn when started with --prompt-suggestions.
func (t *Turn) Suggest(text string) {
	t.send(&claude.PromptSuggestionMessage{Type: claude.SDKPromptSuggestionMessage, Suggestion: text})
}

// Compacted reports a finished compaction, as the CLI does for /compact.
func (t *Turn) Compacted(res agentboot.CompactResult) {
	t.send(agentboot.CompactEvent{Phase: agentboot.CompactStarted})
	t.send(agentboot.CompactEvent{Phase: agentboot.CompactDone, Result: res})
}

// CompactStarting reports only that a compaction began: call it again for a
// repeated start, or end the turn without an outcome for one cut off.
func (t *Turn) CompactStarting() {
	t.send(agentboot.CompactEvent{Phase: agentboot.CompactStarted})
}

// CompactRefused reports a compaction the agent declined.
func (t *Turn) CompactRefused(reason string) {
	t.send(agentboot.CompactEvent{Phase: agentboot.CompactStarted})
	t.send(agentboot.CompactEvent{Phase: agentboot.CompactFailed, Reason: reason})
}

// Use emits a tool call, as Claude Code reports one it makes.
func (t *Turn) Use(id, tool string, input map[string]any) {
	t.send(&claude.ToolUseMessage{Type: "tool_use", Name: tool, Input: input, ToolUseID: id})
}

// Result emits the result of tool call id, as Claude Code reports one.
func (t *Turn) Result(id, output string, isError bool) {
	t.send(&claude.ToolResultMessage{Type: "tool_result", Output: output, ToolUseID: id, IsError: isError})
}

// ResultImage emits the result of tool call id as an image, the way Claude
// Code answers Read on an image file: one base64 image block.
func (t *Turn) ResultImage(id, mediaType, base64Data string) {
	t.send(&claude.ToolResultMessage{Type: "tool_result", ToolUseID: id, Content: []claude.ContentBlock{
		&claude.ImageBlock{Type: claude.ContentBlockTypeImage, Source: claude.ImageSource{Type: "base64", MediaType: mediaType, Data: base64Data}},
	}})
}

// ErrNoAnswer is returned by Approve and Ask when the turn ended first.
var ErrNoAnswer = errors.New("enginetest: the turn ended before an answer")

// Approve asks permission for a tool call and waits for the answer.
func (t *Turn) Approve(id, tool string, input map[string]any) (agentboot.ApprovalResponse, error) {
	t.send(agentboot.ApprovalRequestEvent{ID: id, AgentType: agentboot.AgentTypeClaude, ToolName: tool, Input: input})
	r, err := t.await()
	if err != nil {
		return agentboot.ApprovalResponse{}, err
	}
	resp, _ := r.(agentboot.ApprovalResponse)
	return resp, nil
}

// Ask asks the user a question and waits for the answer.
func (t *Turn) Ask(id, question string) (agentboot.AskResponse, error) {
	t.send(agentboot.AskRequestEvent{ID: id, AgentType: agentboot.AgentTypeClaude, ToolName: "AskUserQuestion", Message: question})
	r, err := t.await()
	if err != nil {
		return agentboot.AskResponse{}, err
	}
	resp, _ := r.(agentboot.AskResponse)
	return resp, nil
}

// AskQuestions asks AskUserQuestion's structured questions (input carries
// "questions") and waits for the answer.
func (t *Turn) AskQuestions(id string, input map[string]any) (agentboot.AskResponse, error) {
	t.send(agentboot.AskRequestEvent{ID: id, AgentType: agentboot.AgentTypeClaude, ToolName: "AskUserQuestion", Input: input})
	r, err := t.await()
	if err != nil {
		return agentboot.AskResponse{}, err
	}
	resp, _ := r.(agentboot.AskResponse)
	return resp, nil
}

func (t *Turn) await() (agentboot.ControlResponse, error) {
	select {
	case r := <-t.resp:
		return r, nil
	case <-t.Ctx.Done():
		return nil, ErrNoAnswer
	}
}

func (t *Turn) send(ev any) {
	if se, ok := ev.(agentboot.StreamEvent); ok {
		t.events <- se
		return
	}
	t.events <- agentboot.MessageEvent{Raw: ev}
}

// Events implements agentboot.ExecutionHandle.
func (t *Turn) Events() <-chan agentboot.StreamEvent { return t.events }

// Respond implements agentboot.ExecutionHandle.
func (t *Turn) Respond(_ string, resp agentboot.ControlResponse) error {
	select {
	case t.resp <- resp:
		return nil
	default:
		return agentboot.ErrUnknownRequestID
	}
}

// Wait implements agentboot.ExecutionHandle.
func (t *Turn) Wait() (*agentboot.Result, error) {
	<-t.done
	return &agentboot.Result{Format: agentboot.OutputFormatText, Output: t.last}, t.err
}

// Cancel implements agentboot.ExecutionHandle.
func (t *Turn) Cancel() {}
