package protocoltest

// Web Tool routes of the duo environment. A "-web" route's tb2 rule carries
// the web_tool flag, so tb2 injects the Server Tool into the upstream request.
// tb1's DuoWebToolModel answers that injected tool with a tool_use; tb2 then
// runs the Server Tool round for real — the mcp-builtin stdio subprocess
// (MaybeRunWebtoolsFixture), the DeepSeek client, and the result formatting —
// and calls tb1 a second time with the tool_result, which tb1 answers with
// text. Only the public DeepSeek endpoint is a fixture (duoWebFixture, served
// by the parent, which is never measured).
//
// This is the path #2899 found unguarded: every round is one more upstream
// SDK call per client request, so a pin per upstream call shows up here at
// twice the plain-route slope.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	"github.com/tingly-dev/tingly-box/vmodel"
	anthropicvm "github.com/tingly-dev/tingly-box/vmodel/anthropic"
)

// DuoWebToolModel is the tb1 vmodel behind the "-web" routes.
const DuoWebToolModel = "duo-web-claude"

// DuoWebFinalText is the text tb1 answers a web-round continuation with; a
// client response carrying it proves the round completed.
const DuoWebFinalText = "duo web round complete"

// duoWebResultBytes sizes the fixture's search result, so the continuation
// request carries a tool_result of realistic size (search snippets).
const duoWebResultBytes = 16 * 1024

// duoWebToolModel answers by request shape, not by a cursor: a request whose
// last message carries a tool_result gets the final text; otherwise a
// request declaring a web_search tool gets a tool_use for it. Concurrent
// requests therefore never interleave each other's rounds.
type duoWebToolModel struct {
	vmodel.BaseMockModel
}

var _ anthropicvm.VirtualModel = (*duoWebToolModel)(nil)

func newDuoWebToolModel() *duoWebToolModel {
	return &duoWebToolModel{BaseMockModel: vmodel.BaseMockModel{
		ID:          DuoWebToolModel,
		Name:        "Duo web-tool Claude",
		Description: "duo Web Tool route: tool_use for the injected web_search, text after its result",
		Type:        vmodel.VirtualModelTypeTool,
	}}
}

// reply picks the concrete mock that serves req.
func (m *duoWebToolModel) reply(req *protocol.AnthropicBetaMessagesRequest) *anthropicvm.MockModel {
	text := &anthropicvm.MockModelConfig{ID: DuoWebToolModel, Content: DuoWebFinalText}
	if req == nil || req.BetaMessageNewParams == nil {
		return anthropicvm.NewMockModel(text)
	}
	if msgs := req.Messages; len(msgs) > 0 {
		for _, block := range msgparam.BetaContent(msgs[len(msgs)-1]) {
			if block.OfToolResult != nil {
				return anthropicvm.NewMockModel(text)
			}
		}
	}
	// Prefer the gateway-injected Server Tool (its wire name embeds
	// mcp_web_search) over a client-native web_search the gateway may keep.
	tool := ""
	for _, t := range req.Tools {
		name := t.GetName()
		if name == nil || !strings.Contains(*name, "web_search") {
			continue
		}
		if tool == "" || strings.Contains(*name, "mcp_web_search") {
			tool = *name
		}
	}
	if tool == "" {
		return anthropicvm.NewMockModel(text)
	}
	return anthropicvm.NewMockModel(&anthropicvm.MockModelConfig{
		ID:      DuoWebToolModel,
		Content: "Searching the web.",
		ToolCalls: []vmodel.ToolCallConfig{{
			ID:        "toolu_duo_web",
			Name:      tool,
			Arguments: map[string]any{"query": "duo web round"},
		}},
	})
}

func (m *duoWebToolModel) HandleAnthropic(req *protocol.AnthropicBetaMessagesRequest) (anthropicvm.VModelResponse, error) {
	return m.reply(req).HandleAnthropic(req)
}

func (m *duoWebToolModel) HandleAnthropicStream(ctx context.Context, req *protocol.AnthropicBetaMessagesRequest, emit func(any)) error {
	return m.reply(req).HandleAnthropicStream(ctx, req, emit)
}

// duoWebFixture stands in for the public DeepSeek tools endpoint. The
// mcp-builtin subprocess reaches it through webtoolsFixtureTransport, which
// rewrites https://api.deepseek.com/... onto this loopback server.
type duoWebFixture struct {
	srv   *httptest.Server
	calls atomic.Int64
}

func newDuoWebFixture() *duoWebFixture {
	f := &duoWebFixture{}
	result := `{"results":[{"title":"duo fixture","url":"https://example.test/duo","summary":"` + duoFiller(duoWebResultBytes) + `"}]}`
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/v1/tools/fetch") {
			_, _ = w.Write([]byte(`{"title":"duo fixture","content":"duo fetched page"}`))
			return
		}
		_, _ = w.Write([]byte(result))
	}))
	return f
}

// URL is the fixture base URL handed to tb2's web-tool source.
func (f *duoWebFixture) URL() string { return f.srv.URL }

// Calls returns how many web-tool backend calls reached the fixture.
func (f *duoWebFixture) Calls() int64 { return f.calls.Load() }

func (f *duoWebFixture) Close() { f.srv.Close() }
