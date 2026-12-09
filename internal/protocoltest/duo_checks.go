package protocoltest

// Functional phase of the duo environment: protocol correctness of one
// conversion route, driven end-to-end over real HTTP through both processes.
//
// The client-facing surface is always Anthropic (v1 or beta), so responses
// are parsed into the shared RoundTripResult shape and verified with the same
// check.Assertion vocabulary the matrix and replay tiers use — one DuoCheck
// per assertion. Only the assertion lists below are duo-specific.

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
	"github.com/tingly-dev/tingly-box/vmodel/benchmark/scenario"
)

// DuoCheck is one functional verification result.
type DuoCheck struct {
	Route  string `json:"route"`
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail,omitempty"`
}

// duoStreamingAssertions verifies a streaming pass: full Anthropic SSE frame
// shape, assembled content, a stop reason, and usage propagated through the
// stream's terminal frames.
func duoStreamingAssertions() []Assertion {
	expect := scenario.Expect{ContentNonEmpty: true, FinishReasonNonEmpty: true, UsagePropagated: true}
	return append([]Assertion{AnthropicStreamShape()}, expect.Assertions()...)
}

// duoNonStreamingAssertions verifies a non-streaming pass: response body
// content and usage.
func duoNonStreamingAssertions() []Assertion {
	expect := scenario.Expect{ContentNonEmpty: true, UsagePropagated: true}
	return expect.Assertions()
}

// RunFunctionalChecks verifies protocol correctness of one conversion route
// with a bodyBytes-sized conversation: streaming SSE shape, assembled
// content, usage propagation, and the non-streaming response body.
func (env *DuoEnv) RunFunctionalChecks(route DuoRoute, bodyBytes int) []DuoCheck {
	var checks []DuoCheck
	add := func(name string, pass bool, detail string) {
		checks = append(checks, DuoCheck{Route: route.Name, Name: name, Pass: pass, Detail: detail})
	}
	env.functionalPass(route, bodyBytes, true, add)
	env.functionalPass(route, bodyBytes, false, add)
	return checks
}

// functionalPass drives one request over the route, parses the response into
// the shared RoundTripResult shape, and runs the pass's assertion list.
func (env *DuoEnv) functionalPass(route DuoRoute, bodyBytes int, streaming bool, add func(name string, pass bool, detail string)) {
	prefix := "nonstream"
	assertions := duoNonStreamingAssertions()
	if streaming {
		prefix = "stream"
		assertions = duoStreamingAssertions()
	}

	webCalls := env.WebToolCalls()
	resp, err := env.post(route, BuildConversationBody(route, bodyBytes, streaming))
	if err != nil {
		add(prefix+"/http", false, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		add(prefix+"/http", false, fmt.Sprintf("status %d: %s", resp.StatusCode, b))
		return
	}
	add(prefix+"/http", true, "200")

	result := &RoundTripResult{IsStreaming: streaming, HTTPStatus: resp.StatusCode}
	if streaming {
		result.StreamEvents, result.RawBody = sse.ReadSSELines(resp.Body)
		fillFromParsedResult(result, assembleFromEvents(result.StreamEvents, protocol.APIStyleAnthropic))
	} else {
		raw, _ := io.ReadAll(resp.Body)
		result.RawBody = raw
		fillFromParsedResult(result, parseFromJSON(raw, protocol.APIStyleAnthropic))
	}

	for _, a := range assertions {
		if aerr := a.Check(result); aerr != nil {
			add(prefix+"/"+a.Name, false, aerr.Error())
		} else {
			add(prefix+"/"+a.Name, true, "")
		}
	}
	if route.Web {
		// The round ran end-to-end: the web backend fixture was called and
		// the client got tb1's answer to the tool_result continuation.
		calls := env.WebToolCalls() - webCalls
		pass := calls >= 1 && strings.Contains(result.Content, DuoWebFinalText) && len(result.ToolCalls) == 0
		add(prefix+"/web-round", pass, fmt.Sprintf("backend calls %d, content %q, client tool calls %d",
			calls, truncate(result.Content, 80), len(result.ToolCalls)))
	}
}
