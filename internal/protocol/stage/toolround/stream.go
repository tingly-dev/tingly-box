package toolround

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
)

// errTruncatedRound is returned when an upstream round ends without
// message_stop while tool calls are held.
var errTruncatedRound = errors.New("tool round: upstream stream ended without message_stop")

func (e *endpoint) Stream(ctx context.Context, call stage.Call) (stage.EventStream, error) {
	request, err := e.prepare(ctx, call)
	if err != nil {
		return nil, err
	}
	s := &roundStream{endpoint: e, ctx: ctx, call: call, request: request}
	if err := s.startRound(); err != nil {
		return nil, err
	}
	return s, nil
}

// heldBlock is a tool_use block withheld until its round is decided.
type heldBlock struct {
	index  int64
	events []anthropic.BetaRawMessageStreamEventUnion
	call   ToolCall
	input  strings.Builder
	// startInput is the input carried by content_block_start, used when the
	// block streams no input_json_delta.
	startInput string
}

// roundStream presents every round of one request as a single client
// message: message_start once, content blocks renumbered contiguously, and
// the final round's message_delta and message_stop.
type roundStream struct {
	endpoint *endpoint
	ctx      context.Context // execution context, threaded through owned calls
	call     stage.Call
	request  *anthropic.BetaMessageNewParams

	current        stage.EventStream
	queue          []stage.Event
	done           bool
	err            error // sticky: once the stream failed, every Next returns it
	started        bool
	nextIndex      int64
	executedRounds int
	searches       int // web searches shown to the client
	committed      bool
	usage          *protocol.TokenUsage

	// pending is a decided round whose owned calls run on the next pull, so
	// the Heartbeat announcing them reaches the client first.
	pending *pendingRound

	// Per round.
	message anthropic.BetaMessage
	live    map[int64]int64 // upstream index -> client index
	held    []*heldBlock
	delta   *anthropic.BetaRawMessageStreamEventUnion
	stop    *anthropic.BetaRawMessageStreamEventUnion

	closeOnce sync.Once
	closeErr  error
}

func (s *roundStream) startRound() error {
	current, err := s.endpoint.next.Stream(s.ctx, stage.Call{Request: s.request, State: s.call.State})
	if err != nil {
		return stage.WrapCommitted(err, s.committed)
	}
	s.current = current
	s.message = anthropic.BetaMessage{}
	s.live = map[int64]int64{}
	s.held = nil
	s.delta, s.stop = nil, nil
	return nil
}

func (s *roundStream) Next(ctx context.Context) (stage.Event, error) {
	if s.err != nil {
		return stage.Event{}, s.err
	}
	event, err := s.next(ctx)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return event, err
}

func (s *roundStream) next(ctx context.Context) (stage.Event, error) {
	for {
		if len(s.queue) > 0 {
			event := s.queue[0]
			s.queue = s.queue[1:]
			return event, nil
		}
		if s.done {
			return stage.Event{}, io.EOF
		}
		if err := ctx.Err(); err != nil {
			return stage.Event{}, err
		}
		if s.pending != nil {
			pending := s.pending
			s.pending = nil
			if err := s.runRound(pending); err != nil {
				return stage.Event{}, err
			}
			continue
		}
		event, err := s.current.Next(ctx)
		if errors.Is(err, io.EOF) {
			if err := s.finishRound(ctx); err != nil {
				return stage.Event{}, err
			}
			continue
		}
		if err != nil {
			return stage.Event{}, stage.WrapCommitted(err, s.committed)
		}
		if err := s.consume(event.Value); err != nil {
			return stage.Event{}, stage.WrapCommitted(err, s.committed)
		}
	}
}

func (s *roundStream) consume(value any) error {
	event, err := betaEvent(value)
	if err != nil {
		return err
	}
	if err := s.message.Accumulate(event); err != nil {
		return fmt.Errorf("tool round: accumulate %s: %w", event.Type, err)
	}
	switch event.Type {
	case "message_start":
		if !s.started {
			s.started = true
			s.emit(event)
		}
	case "content_block_start":
		if event.ContentBlock.Type == "tool_use" {
			s.held = append(s.held, &heldBlock{
				index:      event.Index,
				events:     []anthropic.BetaRawMessageStreamEventUnion{event},
				call:       ToolCall{ID: event.ContentBlock.ID, Name: event.ContentBlock.Name},
				startInput: gjson.Get(rawEvent(event), "content_block.input").Raw,
			})
			return nil
		}
		s.live[event.Index] = s.nextIndex
		s.nextIndex++
		return s.emitAt(event, s.live[event.Index])
	case "content_block_delta", "content_block_stop":
		if block := s.heldBlock(event.Index); block != nil {
			block.events = append(block.events, event)
			if event.Type == "content_block_delta" && event.Delta.Type == "input_json_delta" {
				block.input.WriteString(event.Delta.PartialJSON)
			}
			return nil
		}
		index, ok := s.live[event.Index]
		if !ok {
			return fmt.Errorf("tool round: %s for unknown block %d", event.Type, event.Index)
		}
		return s.emitAt(event, index)
	case "message_delta":
		s.delta = &event
	case "message_stop":
		s.stop = &event
	default:
		s.emit(event)
	}
	return nil
}

func (s *roundStream) heldBlock(index int64) *heldBlock {
	for _, block := range s.held {
		if block.index == index {
			return block
		}
	}
	return nil
}

// finishRound decides the round that just ended: another round, or the
// client's view of this one followed by the end of the message.
func (s *roundStream) finishRound(ctx context.Context) error {
	s.absorb()
	e := s.endpoint
	if s.stop == nil && len(s.held) > 0 {
		// The upstream ended without message_stop: its tool calls may be cut
		// short, so none of them is run or handed to the client.
		return stage.WrapCommitted(errTruncatedRound, s.committed)
	}
	calls := make([]ToolCall, len(s.held))
	for i, block := range s.held {
		block.call.Input = json.RawMessage(block.input.String())
		if len(block.call.Input) == 0 {
			block.call.Input = json.RawMessage(block.startInput)
		}
		if len(block.call.Input) == 0 {
			block.call.Input = json.RawMessage("{}")
		}
		calls[i] = block.call
	}

	p := e.decide(s.ctx, s.request, calls, s.executedRounds)
	if len(p.execute) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.pending = &pendingRound{plan: p, turn: s.message.ToParam()}
		s.queue = append(s.queue, stage.Event{Value: stage.Heartbeat{}})
		return nil
	}
	return s.emitRound(p)
}

type pendingRound struct {
	plan plan
	turn anthropic.BetaMessageParam
}

// runRound executes a decided round's owned calls, then starts the next round
// or ends the message.
func (s *roundStream) runRound(pending *pendingRound) error {
	e := s.endpoint
	var results []anthropic.BetaToolResultBlockParam
	var runs []searchRun
	s.ctx, results, runs = e.execute(s.ctx, s.request, pending.turn, pending.plan.execute)
	s.committed = true
	s.executedRounds++
	if err := s.emitSearches(runs); err != nil {
		return stage.WrapCommitted(err, true)
	}
	if pending.plan.continueLoop {
		s.request = continued(s.request, pending.turn, results)
		return s.startRound()
	}
	if e.config.Owner != nil {
		e.config.Owner.Suspend(s.ctx, pending.turn, results)
	}
	return s.emitRound(pending.plan)
}

// emitRound sends the client's view of the finished round and ends the message.
func (s *roundStream) emitRound(p plan) error {
	for _, block := range s.held {
		if err := s.emitHeld(block, p); err != nil {
			return stage.WrapCommitted(err, s.committed)
		}
	}
	if err := s.emitEnd(p.stopReason); err != nil {
		return stage.WrapCommitted(err, s.committed)
	}
	s.done = true
	return nil
}

func (s *roundStream) emitHeld(block *heldBlock, p plan) error {
	if message, ok := p.blocked[block.call.ID]; ok {
		index := s.take()
		for _, raw := range []string{
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			mustSet(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":""}}`, "delta.text", message),
			`{"type":"content_block_stop","index":0}`,
		} {
			if err := s.emitRaw(raw, index); err != nil {
				return err
			}
		}
		return nil
	}
	if !p.keep[block.call.ID] {
		return nil
	}
	index := s.take()
	input := block.call.Input
	if gate := s.endpoint.config.Gate; gate != nil {
		if restored := gate.Restore(input); len(restored) > 0 && string(restored) != string(input) {
			// Aliases were restored: send the real input as one delta.
			if err := s.emitAt(block.events[0], index); err != nil {
				return err
			}
			if err := s.emitRaw(mustSet(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":""}}`, "delta.partial_json", string(restored)), index); err != nil {
				return err
			}
			return s.emitRaw(`{"type":"content_block_stop","index":0}`, index)
		}
	}
	for _, event := range block.events {
		if err := s.emitAt(event, index); err != nil {
			return err
		}
	}
	return nil
}

func (s *roundStream) emitEnd(stopReason string) error {
	if s.delta != nil {
		delta := *s.delta
		if stopReason != "" && string(delta.Delta.StopReason) != stopReason {
			raw, err := sjson.Set(rawEvent(delta), "delta.stop_reason", stopReason)
			if err != nil {
				return err
			}
			if delta, err = betaEvent(json.RawMessage(raw)); err != nil {
				return err
			}
		}
		if s.searches > 0 {
			raw, err := sjson.Set(rawEvent(delta), "usage.server_tool_use.web_search_requests", s.searches)
			if err != nil {
				return err
			}
			if delta, err = betaEvent(json.RawMessage(raw)); err != nil {
				return err
			}
		}
		s.emit(delta)
	}
	if s.stop != nil {
		s.emit(*s.stop)
	}
	return nil
}

func (s *roundStream) take() int64 {
	index := s.nextIndex
	s.nextIndex++
	return index
}

func (s *roundStream) emit(event anthropic.BetaRawMessageStreamEventUnion) {
	s.queue = append(s.queue, stage.Event{Value: event})
}

func (s *roundStream) emitAt(event anthropic.BetaRawMessageStreamEventUnion, index int64) error {
	if event.Index == index {
		s.emit(event)
		return nil
	}
	return s.emitRaw(rawEvent(event), index)
}

func (s *roundStream) emitRaw(raw string, index int64) error {
	raw, err := sjson.Set(raw, "index", index)
	if err != nil {
		return err
	}
	event, err := betaEvent(json.RawMessage(raw))
	if err != nil {
		return err
	}
	s.emit(event)
	return nil
}

// absorb closes the finished round and folds its summary into the request's.
func (s *roundStream) absorb() {
	if s.current == nil {
		return
	}
	result := s.current.Result()
	s.usage = protocolusage.Add(s.usage, result.Usage)
	_ = s.current.Close()
	s.current = nil
}

func (s *roundStream) Close() error {
	s.closeOnce.Do(func() {
		if s.current != nil {
			s.closeErr = s.current.Close()
		}
	})
	return s.closeErr
}

func (s *roundStream) Result() stage.StreamResult {
	usage := s.usage
	if s.current != nil {
		usage = protocolusage.Add(usage, s.current.Result().Usage)
	}
	return stage.StreamResult{Usage: usage}
}

// betaEvent normalizes an inner event to the Beta union. Bridges may emit
// carriers (such as stream.AnthropicEvent) that expose their wire payload
// through RawJSON.
func betaEvent(value any) (anthropic.BetaRawMessageStreamEventUnion, error) {
	switch event := value.(type) {
	case anthropic.BetaRawMessageStreamEventUnion:
		return event, nil
	case *anthropic.BetaRawMessageStreamEventUnion:
		if event != nil {
			return *event, nil
		}
	case json.RawMessage:
		var out anthropic.BetaRawMessageStreamEventUnion
		if err := json.Unmarshal(event, &out); err != nil {
			return out, fmt.Errorf("tool round: decode event: %w", err)
		}
		return out, nil
	case interface{ RawJSON() string }:
		if raw := event.RawJSON(); raw != "" {
			return betaEvent(json.RawMessage(raw))
		}
	}
	return anthropic.BetaRawMessageStreamEventUnion{}, fmt.Errorf("tool round: event has type %T, want anthropic.BetaRawMessageStreamEventUnion", value)
}

func rawEvent(event anthropic.BetaRawMessageStreamEventUnion) string {
	if raw := event.RawJSON(); raw != "" {
		return raw
	}
	data, _ := json.Marshal(event)
	return string(data)
}

func mustSet(raw, path, value string) string {
	out, err := sjson.Set(raw, path, value)
	if err != nil {
		panic(err)
	}
	return out
}
