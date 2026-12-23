package stream

import (
	"encoding/json"
	"fmt"
	"iter"

	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
	"google.golang.org/genai"
)

// googleResponsesIterator adapts complete Google function-call parts to the
// existing Responses lifecycle converter. It drains trailing usage-only chunks
// and never synthesizes a successful terminal event on a truncated stream.
type googleResponsesIterator struct {
	next     func() (*genai.GenerateContentResponse, error, bool)
	current  openai.ChatCompletionChunk
	err      error
	nextTool int
	seen     map[string]bool
}

func (s *googleResponsesIterator) Current() openai.ChatCompletionChunk { return s.current }
func (s *googleResponsesIterator) Err() error                          { return s.err }
func (s *googleResponsesIterator) Next() bool {
	for {
		resp, err, ok := s.next()
		if !ok {
			return false
		}
		if err != nil {
			s.err = err
			return false
		}
		if resp == nil {
			s.err = fmt.Errorf("nil Google stream response")
			return false
		}
		chunk := map[string]any{}
		if usage := protocolusage.FromGoogle(resp.UsageMetadata); usage != nil {
			chunk["usage"] = usage.ToOpenAIChatUsageMap()
		}
		delta := map[string]any{}
		var text string
		var calls []map[string]any
		finish := ""
		if len(resp.Candidates) > 0 && resp.Candidates[0] != nil {
			candidate := resp.Candidates[0]
			finish = nonstream.MapGoogleFinishReasonToResponsesChat(candidate.FinishReason)
			if candidate.Content != nil {
				for _, part := range candidate.Content.Parts {
					if part == nil {
						continue
					}
					if !part.Thought {
						text += part.Text
					}
					if call := part.FunctionCall; call != nil {
						args, err := nonstream.GoogleFunctionCallArguments(call)
						if err != nil {
							s.err = err
							return false
						}
						id := call.ID
						if id == "" {
							id = ids.Call()
						}
						if s.seen[id] {
							s.err = fmt.Errorf("duplicate Google function call ID")
							return false
						}
						s.seen[id] = true
						calls = append(calls, map[string]any{"id": id, "index": s.nextTool, "type": "function", "function": map[string]string{"name": call.Name, "arguments": args}})
						s.nextTool++
					}
				}
			}
		} else if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" {
			finish = "content_filter"
		}
		if text != "" {
			delta["content"] = text
		}
		if len(calls) > 0 {
			delta["tool_calls"] = calls
		}
		if len(delta) > 0 || finish != "" {
			choice := map[string]any{"index": 0, "delta": delta}
			if finish != "" {
				choice["finish_reason"] = finish
			}
			chunk["choices"] = []any{choice}
		}
		if len(chunk) == 0 {
			continue
		}
		raw, err := json.Marshal(chunk)
		if err != nil {
			s.err = err
			return false
		}
		s.current = openai.ChatCompletionChunk{}
		if err := json.Unmarshal(raw, &s.current); err != nil {
			s.err = err
			return false
		}
		return true
	}
}

func HandleGoogleToResponsesStream(hc *protocol.HandleContext, upstream iter.Seq2[*genai.GenerateContentResponse, error]) (*protocol.TokenUsage, error) {
	next, stop := iter.Pull2(upstream)
	defer stop()
	source := &googleResponsesIterator{next: next, seen: map[string]bool{}}
	conv := NewChatToResponsesConverter(source, hc.ResponseModel, hc.Namespaces)
	usage, err := RunConverter(hc, conv, responsesSSEWriter(hc.GinContext))
	if err != nil {
		if hc.GinContext.Writer.Written() {
			event := wire.NewResponsesStreamErrorEvent(conv.nextSeq(), "stream_failed", protocol.UpstreamMessage(err))
			OpenAIResponsesEvent(hc.GinContext, event.EventType(), event)
		}
		return usage, err
	}
	if hc.GinContext.Request.Context().Err() == nil {
		OpenAISSEDone(hc.GinContext)
	}
	return usage, nil
}
