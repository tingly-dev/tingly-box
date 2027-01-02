// Package virtualserver provides the HTTP handler for virtual model endpoints.
// It serves OpenAI Chat and Anthropic Messages API formats backed by separate
// per-provider virtual model registries.
//
// This is the production HTTP surface for internal/virtualmodel: the parent
// server mounts it under /virtual/v1/* so end users can reach the synthetic
// provider for onboarding, demos, and dry-runs without configuring a real
// upstream provider. Test consumers do not depend on this package; they use
// the registry primitives in internal/virtualmodel directly.
package virtualserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/autoclassify"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/token"
	"github.com/tingly-dev/tingly-box/vmodel"

	anthropicvm "github.com/tingly-dev/tingly-box/vmodel/anthropic"
	decisionvm "github.com/tingly-dev/tingly-box/vmodel/decision"
	openaivm "github.com/tingly-dev/tingly-box/vmodel/openai"
)

// Handler handles HTTP requests for virtual model endpoints.
type Handler struct {
	anthropicReg *anthropicvm.Registry
	openaiReg    *openaivm.Registry
	decisionReg  *decisionvm.Registry
}

// NewHandler creates a new Handler backed by the given per-provider registries.
func NewHandler(anthropicReg *anthropicvm.Registry, openaiReg *openaivm.Registry, decisionReg *decisionvm.Registry) *Handler {
	return &Handler{anthropicReg: anthropicReg, openaiReg: openaiReg, decisionReg: decisionReg}
}

// NotSupported answers 501 for endpoints the virtual models do not simulate
// (embeddings, images, count_tokens, ...). Mounted as the private server's
// NoRoute handler. The envelope follows the protocol of the path's root so
// each SDK surfaces a clean API error.
func (h *Handler) NotSupported(c *gin.Context) {
	detail := gin.H{
		"message": fmt.Sprintf("%s is not supported by vmodel", c.Request.URL.Path),
		"type":    "not_supported_error",
	}
	if strings.HasPrefix(c.Request.URL.Path, "/anthropic/") {
		c.JSON(http.StatusNotImplemented, gin.H{"type": "error", "error": detail})
		return
	}
	c.JSON(http.StatusNotImplemented, gin.H{"error": detail})
}

// ListModels handles GET /virtual/v1/models — returns the union of both registries.
//
// Deprecated: prefer ListOpenAIModels / ListAnthropicModels for the
// protocol-split entrypoints. Retained for the legacy mixed-protocol route
// and for test fixtures that want both registries on one endpoint.
func (h *Handler) ListModels(c *gin.Context) {
	models := h.anthropicReg.ListModels()
	models = append(models, h.openaiModels()...)
	c.JSON(http.StatusOK, OpenAIModelsResponse{
		Object: "list",
		Data:   models,
	})
}

// ListOpenAIModels handles GET /virtual/openai/v1/models — returns only the
// OpenAI-protocol registry so clients pointed at the OpenAI base URL don't
// see Anthropic-only model IDs they cannot dispatch.
func (h *Handler) ListOpenAIModels(c *gin.Context) {
	c.JSON(http.StatusOK, OpenAIModelsResponse{
		Object: "list",
		Data:   h.openaiModels(),
	})
}

// openaiModels is everything reachable through an OpenAI-style base URL: chat
// models plus the decision models served by its /decisions endpoint.
func (h *Handler) openaiModels() []vmodel.Model {
	chat, dec := h.openaiReg.ListModels(), h.decisionReg.ListModels()
	return append(append(make([]vmodel.Model, 0, len(chat)+len(dec)), chat...), dec...)
}

// ListAnthropicModels handles GET /virtual/anthropic/v1/models — returns
// only the Anthropic-protocol registry in Anthropic's native envelope shape
// (data + first_id/last_id/has_more, no "object" field).
func (h *Handler) ListAnthropicModels(c *gin.Context) {
	models := h.anthropicReg.ListModels()
	resp := AnthropicModelsResponse{Data: models, HasMore: false}
	if len(models) > 0 {
		resp.FirstID = models[0].ID
		resp.LastID = models[len(models)-1].ID
	}
	c.JSON(http.StatusOK, resp)
}

// ChatCompletions handles POST /virtual/v1/chat/completions.
func (h *Handler) ChatCompletions(c *gin.Context) {
	var req ChatCompletionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
			"message": "Invalid request body: " + err.Error(),
			"type":    "invalid_request_error",
		}})
		return
	}
	if req.Model == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
			"message": "Model is required",
			"type":    "invalid_request_error",
		}})
		return
	}

	vm := h.openaiReg.Get(req.Model)
	if vm == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
			"message": fmt.Sprintf("Model not found: %s", req.Model),
			"type":    "invalid_request_error",
		}})
		return
	}

	// Resolve per-request behaviour (sequence models advance their cursor
	// here, exactly once) into a concrete snapshot before any dispatch.
	vm = openaivm.Snapshot(vm)

	if e := vmodel.ExtractErrorInjection(vm); e != nil && e.Stage == vmodel.ErrorStagePreContent {
		writePreContentErrorOpenAI(c, e)
		return
	}

	if req.Stream {
		h.handleOpenAIStreaming(c, &req, vm)
	} else {
		h.handleOpenAINonStreaming(c, &req, vm)
	}
}

// Messages handles POST /virtual/v1/messages (Anthropic format).
//
// Accepts both Anthropic v1 and beta wire formats. The query parameter
// "beta=true" mirrors the real Anthropic API gating used in
// internal/server/anthropic.go. Internally everything is canonicalized to
// the beta superset struct so vmodel implementations only deal with one
// request shape.
func (h *Handler) Messages(c *gin.Context) {
	var req AnthropicMessageRequest
	// Keep the raw body: `safeguards` (auto mode's server-side review request)
	// is not part of the typed request.
	if raw, err := io.ReadAll(c.Request.Body); err == nil {
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		if _, ok := autoclassify.HasSafeguards(raw); ok {
			c.Set(safeguardsRequestedKey, true)
		}
	}
	if c.Query("beta") == "true" {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"type": "error", "error": gin.H{
				"type":    "invalid_request_error",
				"message": "Invalid request body: " + err.Error(),
			}})
			return
		}
	} else {
		var v1 protocol.AnthropicMessagesRequest
		if err := c.ShouldBindJSON(&v1); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"type": "error", "error": gin.H{
				"type":    "invalid_request_error",
				"message": "Invalid request body: " + err.Error(),
			}})
			return
		}
		lifted, err := liftAnthropicV1ToBeta(v1)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"type": "error", "error": gin.H{
				"type":    "invalid_request_error",
				"message": "Invalid request body: " + err.Error(),
			}})
			return
		}
		req = lifted
	}
	if req.Model == "" {
		c.JSON(http.StatusBadRequest, gin.H{"type": "error", "error": gin.H{
			"type":    "invalid_request_error",
			"message": "Model is required",
		}})
		return
	}

	vm := h.anthropicReg.Get(req.Model)
	if vm == nil {
		c.JSON(http.StatusNotFound, gin.H{"type": "error", "error": gin.H{
			"type":    "not_found_error",
			"message": fmt.Sprintf("Model not found: %s", req.Model),
		}})
		return
	}

	// Resolve per-request behaviour (sequence models advance their cursor
	// here, exactly once) into a concrete snapshot before any dispatch.
	vm = anthropicvm.Snapshot(vm)

	if e := vmodel.ExtractErrorInjection(vm); e != nil && e.Stage == vmodel.ErrorStagePreContent {
		writePreContentErrorAnthropic(c, e)
		return
	}

	if req.Stream {
		h.handleAnthropicStreaming(c, &req, vm)
	} else {
		h.handleAnthropicNonStreaming(c, &req, vm)
	}
}

// ── Anthropic handlers ────────────────────────────────────────────────────────

func (h *Handler) handleAnthropicNonStreaming(c *gin.Context, req *AnthropicMessageRequest, vm anthropicvm.VirtualModel) {
	if d := vm.SimulatedDelay(); d > 0 {
		time.Sleep(d)
	}

	resp, err := vm.HandleAnthropic(req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"type": "error", "error": gin.H{
			"type":    "api_error",
			"message": err.Error(),
		}})
		return
	}

	content := vmodelContentToAnthropic(resp)

	var results json.RawMessage
	if rv, ok := vm.(anthropicvm.SafeguardReviewer); ok && c.GetBool(safeguardsRequestedKey) {
		results = rv.SafeguardResults(toolUsesOf(content))
	}

	c.JSON(http.StatusOK, AnthropicMessageResponse{
		SafeguardResults: results,
		ID:               fmt.Sprintf("msg_virtual_%d", time.Now().Unix()),
		Type:             "message",
		Role:             "assistant",
		Model:            req.Model,
		StopReason:       anthropicStopReason(string(resp.StopReason)),
		Content:          content,
		Usage: AnthropicUsage{
			InputTokens:  token.EstimateBetaAnthropicTokens(req.Messages),
			OutputTokens: token.EstimateTokensString(vmodelTextContent(resp)),
		},
	})
}

// anthropicStopReason maps the finish reasons shared by the mock models (the
// OpenAI vocabulary: stop/length/tool_calls) onto Anthropic's stop_reason
// values, which is what an Anthropic client expects to read. Values that are
// already Anthropic's pass through.
func anthropicStopReason(r string) string {
	switch r {
	case "", "stop":
		return "end_turn"
	case "length":
		return "max_tokens"
	case "tool_calls":
		return "tool_use"
	}
	return r
}

func (h *Handler) handleAnthropicStreaming(c *gin.Context, req *AnthropicMessageRequest, vm anthropicvm.VirtualModel) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	msgID := fmt.Sprintf("msg_virtual_%d", time.Now().Unix())
	midInj := midStreamInjection(vm)
	gate := newMidStreamGate(midInj)

	c.Stream(func(w io.Writer) bool {
		if d := vm.SimulatedDelay(); d > 0 {
			time.Sleep(d)
		}

		var explicitUsage *vmodel.MockUsage
		var stopReason string
		// Count streamed text bytes so the terminal usage fallback can estimate
		// output tokens (the len/4 rule of token.EstimateTokensString — no need
		// to retain the text itself). Real Anthropic ALWAYS reports usage (input
		// on message_start, output on message_delta); models without an explicit
		// UsageEvent get the same estimate the non-streaming handler uses.
		var streamedBytes int
		var streamedTools []autoclassify.ToolUse
		estimatedInput := token.EstimateBetaAnthropicTokens(req.Messages)

		// Track which content-block indices have an open content_block_start so
		// we emit a matching start before the first delta and a stop for every
		// open block before message_delta. The real Anthropic wire protocol
		// always brackets deltas with start/stop, and the official SDK's stream
		// accumulator rejects a delta that arrives without a preceding start.
		startedBlocks := map[int]bool{}
		var startOrder []int
		// startBlock emits a content_block_start for a text/thinking block once
		// per index; the given content_block payload seeds the block (e.g. empty
		// text or empty thinking) before its deltas arrive.
		startBlock := func(index int, contentBlock map[string]interface{}) {
			if startedBlocks[index] {
				return
			}
			startedBlocks[index] = true
			startOrder = append(startOrder, index)
			data, _ := json.Marshal(map[string]interface{}{
				"type":          "content_block_start",
				"index":         index,
				"content_block": contentBlock,
			})
			fmt.Fprintf(w, "event: content_block_start\ndata: %s\n\n", data)
		}
		startTextBlock := func(index int) {
			startBlock(index, map[string]interface{}{"type": "text", "text": ""})
		}
		startThinkingBlock := func(index int) {
			startBlock(index, map[string]interface{}{"type": "thinking", "thinking": ""})
		}
		stopAllBlocks := func() {
			for _, index := range startOrder {
				data, _ := json.Marshal(map[string]interface{}{"type": "content_block_stop", "index": index})
				fmt.Fprintf(w, "event: content_block_stop\ndata: %s\n\n", data)
			}
			startOrder = nil
			startedBlocks = map[int]bool{}
		}

		err := vm.HandleAnthropicStream(c.Request.Context(), req, func(ev any) {
			if gate != nil {
				switch ev.(type) {
				case anthropicvm.DoneEvent, anthropicvm.UsageEvent:
					return // suppress terminal events; handler applies break instead
				default:
					if !gate.Allow() {
						return
					}
				}
			}
			switch e := ev.(type) {
			case anthropicvm.StreamStartEvent:
				id := e.MsgID
				if id == "" {
					id = msgID
				}
				// Real Anthropic opens with an empty content array and a null
				// stop_reason (both are filled in by the deltas that follow).
				// Claude Code abandons a stream that opens with `content: null`
				// and silently retries without streaming.
				data, _ := json.Marshal(map[string]interface{}{
					"type": "message_start",
					"message": map[string]interface{}{
						"id": id, "type": "message", "role": "assistant", "model": req.Model,
						"content": []AnthropicContent{}, "stop_reason": nil, "stop_sequence": nil,
						"usage": AnthropicUsage{InputTokens: estimatedInput},
					},
				})
				fmt.Fprintf(w, "event: message_start\ndata: %s\n\n", data)
				fmt.Fprint(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
			case anthropicvm.TextDeltaEvent:
				streamedBytes += len(e.Text)
				startTextBlock(e.Index)
				data, _ := json.Marshal(AnthropicStreamEvent{
					Type:  "content_block_delta",
					Index: &e.Index,
					Delta: &AnthropicDelta{Type: "text_delta", Text: e.Text},
				})
				fmt.Fprintf(w, "event: content_block_delta\ndata: %s\n\n", data)
			case anthropicvm.ThinkingDeltaEvent:
				startThinkingBlock(e.Index)
				data, _ := json.Marshal(AnthropicStreamEvent{
					Type:  "content_block_delta",
					Index: &e.Index,
					Delta: &AnthropicDelta{Type: "thinking_delta", Thinking: e.Thinking},
				})
				fmt.Fprintf(w, "event: content_block_delta\ndata: %s\n\n", data)
			case anthropicvm.ToolUseEvent:
				streamedTools = append(streamedTools, autoclassify.ToolUse{ID: e.ID, Name: e.Name, Input: e.Input})
				startedBlocks[e.Index] = true
				startOrder = append(startOrder, e.Index)
				data, _ := json.Marshal(map[string]interface{}{
					"type":  "content_block_start",
					"index": e.Index,
					"content_block": map[string]interface{}{
						"type":  "tool_use",
						"id":    e.ID,
						"name":  e.Name,
						"input": json.RawMessage(e.Input),
					},
				})
				fmt.Fprintf(w, "event: content_block_start\ndata: %s\n\n", data)
			case anthropicvm.UsageEvent:
				u := e.Usage
				explicitUsage = &u
			case anthropicvm.DoneEvent:
				stopReason = anthropicStopReason(e.StopReason)
				// Close any open content blocks before the terminal events, so
				// the stream is start→delta(s)→stop bracketed per block.
				stopAllBlocks()
				// Emit message_delta with stop_reason + usage (Anthropic
				// places terminal usage on message_delta, not message_stop).
				deltaPayload := map[string]interface{}{
					"type": "message_delta",
					"delta": map[string]interface{}{
						"stop_reason":   stopReason,
						"stop_sequence": nil,
					},
				}
				usageMap := map[string]interface{}{}
				if explicitUsage != nil {
					usageMap["input_tokens"] = explicitUsage.PromptTokens
					usageMap["output_tokens"] = explicitUsage.CompletionTokens
					if explicitUsage.CachedInputTokens > 0 {
						usageMap["cache_read_input_tokens"] = explicitUsage.CachedInputTokens
					}
					if explicitUsage.CacheWriteTokens > 0 {
						usageMap["cache_creation_input_tokens"] = explicitUsage.CacheWriteTokens
					}
					if explicitUsage.ReasoningTokens > 0 {
						// Anthropic nests this under output_tokens_details, not a flat key.
						usageMap["output_tokens_details"] = map[string]interface{}{
							"thinking_tokens": explicitUsage.ReasoningTokens,
						}
					}
				} else {
					// Estimate fallback, mirroring the non-streaming handler:
					// real Anthropic always reports terminal usage here.
					// (len+3)/4 matches token.EstimateTokensString.
					usageMap["input_tokens"] = estimatedInput
					usageMap["output_tokens"] = int64((streamedBytes + 3) / 4)
				}
				deltaPayload["usage"] = usageMap
				if rv, ok := vm.(anthropicvm.SafeguardReviewer); ok && c.GetBool(safeguardsRequestedKey) {
					// The review rides in `delta`, like the real API.
					deltaPayload["delta"].(map[string]interface{})["safeguard_results"] = rv.SafeguardResults(streamedTools)
				}
				data, _ := json.Marshal(deltaPayload)
				fmt.Fprintf(w, "event: message_delta\ndata: %s\n\n", data)

				stopData, _ := json.Marshal(AnthropicStreamEvent{Type: "message_stop"})
				fmt.Fprintf(w, "event: message_stop\ndata: %s\n\n", stopData)
			}
			c.Writer.Flush()
		})
		if err != nil {
			errData, _ := json.Marshal(map[string]interface{}{
				"type": "error",
				"error": map[string]interface{}{
					"type":    "api_error",
					"message": err.Error(),
				},
			})
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", errData)
			c.Writer.Flush()
		} else if midInj != nil {
			applyMidStreamBreakAnthropic(c, w, midInj)
		}
		return false
	})
}

// newMidStreamGate constructs a counting gate for mid-stream injection, or
// returns nil when no injection is configured. The gate is owned by the
// handler (not the model): the model's stream loop emits freely; the handler's
// emit wrapper intercepts after the configured event count.
func newMidStreamGate(midInj *vmodel.ErrorInjection) *vmodel.EmitGate {
	if midInj == nil {
		return nil
	}
	cutoff := midInj.AfterEvents
	if cutoff <= 0 {
		cutoff = 1
	}
	return vmodel.NewEmitGate(cutoff)
}

// ── OpenAI handlers ───────────────────────────────────────────────────────────

func (h *Handler) handleOpenAINonStreaming(c *gin.Context, req *ChatCompletionRequest, vm openaivm.VirtualModel) {
	if d := vm.SimulatedDelay(); d > 0 {
		time.Sleep(d)
	}

	resp, err := vm.HandleOpenAIChat(req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
			"message": err.Error(),
			"type":    "api_error",
		}})
		return
	}

	finishReason := resp.FinishReason
	outputTokens := token.EstimateTokensString(resp.Content)
	toolCalls := vmodelToolCallsToOpenAI(resp.ToolCalls)

	c.JSON(http.StatusOK, ChatCompletionResponse{
		ID:      fmt.Sprintf("chatcmpl-virtual-%d", time.Now().Unix()),
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []Choice{{
			Index:        0,
			Message:      Message{Content: resp.Content, ToolCalls: toolCalls},
			FinishReason: finishReason,
		}},
		Usage: Usage{
			PromptTokens:     token.EstimateMessagesTokens(req.Messages),
			CompletionTokens: outputTokens,
			TotalTokens:      token.EstimateMessagesTokens(req.Messages) + outputTokens,
		},
	})
}

func (h *Handler) handleOpenAIStreaming(c *gin.Context, req *ChatCompletionRequest, vm openaivm.VirtualModel) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "Cache-Control")
	midInj := midStreamInjection(vm)
	gate := newMidStreamGate(midInj)

	if _, ok := c.Writer.(http.Flusher); !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
			"message": "Streaming not supported by this connection",
			"type":    "api_error",
			"code":    "streaming_unsupported",
		}})
		return
	}

	c.Stream(func(w io.Writer) bool {
		if d := vm.SimulatedDelay(); d > 0 {
			time.Sleep(d)
		}

		chunkIndex := 0
		var finishReason string
		var completionText string
		var explicitUsage *vmodel.MockUsage

		err := vm.HandleOpenAIChatStream(c.Request.Context(), req, func(ev any) {
			select {
			case <-c.Request.Context().Done():
				logrus.Debug("Client disconnected during streaming")
				return
			default:
			}
			if gate != nil {
				switch ev.(type) {
				case openaivm.DoneEvent, openaivm.UsageEvent:
					return // suppress terminal events; handler applies break instead
				default:
					if !gate.Allow() {
						return
					}
				}
			}
			switch e := ev.(type) {
			case openaivm.DeltaEvent:
				chunkIndex = e.Index + 1
				completionText += e.Content
				data, _ := json.Marshal(ChatCompletionStreamResponse{
					ID:      fmt.Sprintf("chatcmpl-virtual-%d", time.Now().Unix()),
					Created: time.Now().Unix(),
					Model:   req.Model,
					Choices: []StreamChoice{{
						Index:        int64(e.Index),
						Delta:        Delta{Content: e.Content},
						FinishReason: "",
					}},
				})
				c.SSEvent("", string(data))
			case openaivm.ToolEvent:
				tc := vmodelToolCallsToOpenAI([]openaivm.VToolCall{e.ToolCall})
				if len(tc) > 0 {
					data, _ := json.Marshal(ChatCompletionStreamResponse{
						ID:      fmt.Sprintf("chatcmpl-virtual-%d", time.Now().Unix()),
						Created: time.Now().Unix(),
						Model:   req.Model,
						Choices: []StreamChoice{{
							Index: 0,
							Delta: Delta{ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{{
								Index:    int64(e.Index),
								ID:       tc[0].ID,
								Type:     "function",
								Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{Name: tc[0].Function.Name, Arguments: tc[0].Function.Arguments},
							}}},
						}},
					})
					c.SSEvent("", string(data))
				}
			case openaivm.UsageEvent:
				u := e.Usage
				explicitUsage = &u
			case openaivm.DoneEvent:
				finishReason = e.FinishReason
				data, _ := json.Marshal(ChatCompletionStreamResponse{
					ID:      fmt.Sprintf("chatcmpl-virtual-%d", time.Now().Unix()),
					Created: time.Now().Unix(),
					Model:   req.Model,
					Choices: []StreamChoice{{Index: int64(chunkIndex), Delta: Delta{}, FinishReason: finishReason}},
				})
				c.SSEvent("", string(data))
			}
			c.Writer.Flush()
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
				"message": err.Error(),
				"type":    "api_error",
			}})
			return false
		}

		if midInj != nil {
			applyMidStreamBreakOpenAI(c, w, midInj)
			return false
		}

		// Mirror real OpenAI: when stream_options.include_usage=true (or the
		// mock advertised an explicit UsageEvent), emit a trailing usage-only
		// chunk (choices:[], usage:{...}) after the finish_reason chunk and
		// before [DONE]. Explicit MockUsage takes precedence so tests get
		// deterministic, fully-populated values (including cached prompt
		// tokens and reasoning tokens).
		if req.StreamOptions.IncludeUsage.Value || explicitUsage != nil {
			usage := openai.CompletionUsage{}
			if explicitUsage != nil {
				usage.PromptTokens = explicitUsage.PromptTokens
				usage.CompletionTokens = explicitUsage.CompletionTokens
				usage.TotalTokens = explicitUsage.PromptTokens + explicitUsage.CompletionTokens
				if explicitUsage.CachedInputTokens > 0 {
					usage.PromptTokensDetails.CachedTokens = explicitUsage.CachedInputTokens
				}
				// gpt-5.6+ reports cache writes alongside reads; both are
				// disjoint subsets of prompt_tokens.
				if explicitUsage.CacheWriteTokens > 0 {
					usage.PromptTokensDetails.CacheWriteTokens = explicitUsage.CacheWriteTokens
				}
				if explicitUsage.ReasoningTokens > 0 {
					usage.CompletionTokensDetails.ReasoningTokens = explicitUsage.ReasoningTokens
				}
			} else {
				promptTokens := token.EstimateMessagesTokens(req.Messages)
				completionTokens := token.EstimateTokensString(completionText)
				usage.PromptTokens = int64(promptTokens)
				usage.CompletionTokens = int64(completionTokens)
				usage.TotalTokens = int64(promptTokens + completionTokens)
			}
			usageChunk := ChatCompletionStreamResponse{
				ID:      fmt.Sprintf("chatcmpl-virtual-%d", time.Now().Unix()),
				Created: time.Now().Unix(),
				Model:   req.Model,
				Choices: []StreamChoice{},
				Usage:   usage,
			}
			data, _ := json.Marshal(usageChunk)
			c.SSEvent("", string(data))
			c.Writer.Flush()
		}

		c.SSEvent("", "[DONE]")
		c.Writer.Flush()
		return false
	})
}

// ── response conversion helpers ───────────────────────────────────────────────

// vmodelTextContent extracts concatenated text from Anthropic response content blocks.
func vmodelTextContent(resp anthropicvm.VModelResponse) string {
	s := ""
	for _, blk := range resp.Content {
		if blk.OfText != nil {
			s += blk.OfText.Text
		}
	}
	return s
}

func vmodelContentToAnthropic(resp anthropicvm.VModelResponse) []AnthropicContent {
	out := make([]AnthropicContent, 0, len(resp.Content))
	for _, blk := range resp.Content {
		if blk.OfText != nil {
			out = append(out, AnthropicContent{Type: "text", Text: blk.OfText.Text})
		} else if blk.OfToolUse != nil {
			inputJSON, _ := json.Marshal(blk.OfToolUse.Input)
			out = append(out, AnthropicContent{
				Type:  "tool_use",
				ID:    blk.OfToolUse.ID,
				Name:  blk.OfToolUse.Name,
				Input: inputJSON,
			})
		}
	}
	return out
}

// liftAnthropicV1ToBeta canonicalizes an Anthropic v1 request into the beta
// superset struct via JSON round-trip. Beta extends v1 strictly (extra fields
// like Container, Speed, ServiceTier), so the v1 wire format is a valid subset
// of the beta one.
func liftAnthropicV1ToBeta(v1 protocol.AnthropicMessagesRequest) (AnthropicMessageRequest, error) {
	raw, err := json.Marshal(v1)
	if err != nil {
		return AnthropicMessageRequest{}, err
	}
	var beta AnthropicMessageRequest
	if err := json.Unmarshal(raw, &beta); err != nil {
		return AnthropicMessageRequest{}, err
	}
	return beta, nil
}

// vmodelToolCallsToOpenAI converts VToolCall slice to OpenAI SDK tool call format.
func vmodelToolCallsToOpenAI(calls []openaivm.VToolCall) []openai.ChatCompletionMessageToolCallUnion {
	if len(calls) == 0 {
		return nil
	}
	out := make([]openai.ChatCompletionMessageToolCallUnion, 0, len(calls))
	for _, tc := range calls {
		out = append(out, openai.ChatCompletionMessageToolCallUnion{
			ID:   tc.ID,
			Type: "function",
			Function: openai.ChatCompletionMessageFunctionToolCallFunction{
				Name:      tc.Name,
				Arguments: tc.Arguments,
			},
		})
	}
	return out
}

// safeguardsRequestedKey marks a request that carries auto mode's `safeguards`.
const safeguardsRequestedKey = "vmodel.safeguards_requested"

func toolUsesOf(content []AnthropicContent) []autoclassify.ToolUse {
	var uses []autoclassify.ToolUse
	for _, b := range content {
		if b.Type == "tool_use" {
			uses = append(uses, autoclassify.ToolUse{ID: b.ID, Name: b.Name, Input: b.Input})
		}
	}
	return uses
}
