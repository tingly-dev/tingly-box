package protocoltest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// expectedDuoContent reads the deterministic upstream independently of either
// gateway. Cache before measured workloads so baseline calls never inflate load
// throughput or measured child allocations. Text is compared without trimming,
// whitespace folding or Unicode normalization.
func (env *DuoEnv) expectedDuoContent(route DuoRoute, streaming bool) (string, error) {
	env.contentMu.Lock()
	defer env.contentMu.Unlock()
	key := fmt.Sprintf("%s/%t", route.Name, streaming)
	if content, ok := env.contents[key]; ok {
		return content, nil
	}
	if env.TB1 == nil {
		return "", fmt.Errorf("upstream instance is required for content consistency")
	}
	content, err := env.fetchDuoContent(route, false)
	if err != nil {
		return "", err
	}
	if route.Web && streaming {
		// The production stream forwards the text preceding the owned tool call
		// as well as the continuation. Nonstream returns only the final answer.
		first, err := env.fetchDuoContent(route, true)
		if err != nil {
			return "", err
		}
		content = first + content
	}
	if env.contents == nil {
		env.contents = make(map[string]string)
	}
	env.contents[key] = content
	return content, nil
}

func (env *DuoEnv) fetchDuoContent(route DuoRoute, webFirstRound bool) (string, error) {
	body := map[string]any{"model": duoTargetVModel(route), "stream": false, "max_tokens": 1024}
	path := "/virtual/openai/v1/chat/completions"
	style := protocol.APIStyleOpenAI
	if route.Target == "responses" {
		path = "/virtual/openai/v1/responses"
		body["input"] = "content consistency probe"
	} else {
		body["messages"] = []any{map[string]any{"role": "user", "content": "content consistency probe"}}
	}
	if route.Target == "anthropic" {
		path = "/virtual/anthropic/v1/messages"
		style = protocol.APIStyleAnthropic
	}
	if webFirstRound {
		body["tools"] = []any{map[string]any{"name": "web_search", "description": "baseline web tool", "input_schema": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, env.TB1.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env.TB1.ModelToken)
	resp, err := env.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("upstream baseline: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("upstream baseline HTTP %d", resp.StatusCode)
	}
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("upstream baseline read: %w", err)
	}
	parsed := parseFromJSON(raw, style)
	if parsed.Content == "" {
		return "", fmt.Errorf("upstream baseline has no text content")
	}
	return parsed.Content, nil
}

// Keep mismatch diagnostics bounded even for megabyte backpressure responses.
func duoContentAssertion(expected string) Assertion {
	return Assertion{Name: "content_consistency", Check: func(result *RoundTripResult) error {
		if result.Content == expected {
			return nil
		}
		offset := 0
		for offset < len(result.Content) && offset < len(expected) && result.Content[offset] == expected[offset] {
			offset++
		}
		return fmt.Errorf("upstream content mismatch at byte %d: received %d bytes, expected %d bytes", offset, len(result.Content), len(expected))
	}}
}

func readDuoStream(reader io.Reader) (*RoundTripResult, int, error) {
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, 0, err
	}
	result := &RoundTripResult{IsStreaming: true, HTTPStatus: http.StatusOK}
	result.RawBody = raw
	result.StreamEvents, err = parseDuoFrames(raw)
	if err != nil {
		return nil, 0, err
	}
	result.StreamCompleted = true
	fillFromParsedResult(result, assembleFromEvents(result.StreamEvents, protocol.APIStyleAnthropic))
	events := 0
	for _, line := range result.StreamEvents {
		if strings.HasPrefix(line, "event:") {
			events++
		}
	}
	return result, events, nil
}

func validateDuoStream(result *RoundTripResult, expected string) error {
	for _, assertion := range append(duoStreamingAssertions(), duoContentAssertion(expected)) {
		if err := assertion.Check(result); err != nil {
			return fmt.Errorf("%s: %w", assertion.Name, err)
		}
	}
	return nil
}
