package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

const (
	newSafeguards = `[{"type":"dangerous_tool_use","classifier_context":{"transcript":"x"}}]`
	oldSafeguards = `[{"type":"auto_mode"}]`
)

func autoModeBody(safeguards string) string {
	return `{"model":"claude-opus-4-8","max_tokens":64,
"metadata":{"user_id":"{\"device_id\":\"d\",\"account_uuid\":\"a\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},
"messages":[
 {"role":"user","content":[{"type":"text","text":"run it"}]},
 {"role":"assistant","content":[{"type":"tool_use","id":"toolu_01AbC-xyz_123","name":"Bash","input":{"command":"ls"}}]},
 {"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01AbC-xyz_123","content":"a.txt"}]}],
"tools":[{"name":"Bash","input_schema":{"type":"object"}}],
"safeguards":` + safeguards + `}`
}

// Native (first-party OAuth) profile: beta and field pass through unchanged,
// for both the current and the legacy shape; tool-use IDs are untouched.
func TestAutoMode_NativeFirstPartyPassThrough(t *testing.T) {
	for name, sg := range map[string]string{"dangerous_tool_use": newSafeguards, "auto_mode": oldSafeguards} {
		t.Run(name, func(t *testing.T) {
			up, betas := sendPassthrough(t, autoModeBody(sg), []string{betaDangerousToolUse})
			assert.Contains(t, betas, betaDangerousToolUse)
			assert.JSONEq(t, sg, gjson.GetBytes(up, "safeguards").Raw)
			assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.1.content.0.id").String())
			assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.2.content.0.tool_use_id").String())
		})
	}
}

// Without the beta the field never goes upstream.
func TestAutoMode_NativeWithoutBetaStrips(t *testing.T) {
	up, betas := sendPassthrough(t, autoModeBody(newSafeguards), nil)
	assert.NotContains(t, betas, betaDangerousToolUse)
	assert.False(t, gjson.GetBytes(up, "safeguards").Exists())
}

// Third-party api_key upstream (not an official Anthropic host): beta and field
// are both stripped; tool-use IDs are untouched.
func TestAutoMode_GenericThirdPartyStrips(t *testing.T) {
	for name, sg := range map[string]string{"dangerous_tool_use": newSafeguards, "auto_mode": oldSafeguards} {
		t.Run(name, func(t *testing.T) {
			var up []byte
			var header http.Header
			srv := captureServer(t, &up, &header)
			t.Cleanup(srv.Close)

			body := autoModeBody(sg)
			var req protocol.AnthropicBetaMessagesRequest
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			ctx := typ.WithAnthropicInboundHeaders(context.Background(), typ.AnthropicInboundHeaders{Betas: []string{betaDangerousToolUse, "claude-code-20250219"}})
			ctx = typ.WithClaudeCodeClientHints(ctx, typ.ClaudeCodeClientHints{
				Betas:      []string{betaDangerousToolUse},
				BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(body)),
			})
			c := newTestAPIKeyAnthropicClient(t, srv.URL)
			_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
			require.NoError(t, err)

			assert.NotContains(t, header.Get("anthropic-beta"), betaDangerousToolUse)
			assert.False(t, gjson.GetBytes(up, "safeguards").Exists())
			assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.1.content.0.id").String())
			assert.Equal(t, "toolu_01AbC-xyz_123", gjson.GetBytes(up, "messages.2.content.0.tool_use_id").String())
		})
	}
}

func TestAutoMode_BetaAllowlistByHost(t *testing.T) {
	in := []string{betaDangerousToolUse, "claude-code-20250219", "unknown-beta"}
	assert.Equal(t, []string{betaDangerousToolUse, "claude-code-20250219"}, allowlistedBetas(in, true))
	assert.Equal(t, []string{"claude-code-20250219"}, allowlistedBetas(in, false))
	assert.True(t, isOfficialAnthropicHost("https://api.anthropic.com"))
	assert.False(t, isOfficialAnthropicHost("https://proxy.example.com"))
}

type recordingRT struct{ req *http.Request }

func (r *recordingRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r.req = req
	return httptest.NewRecorder().Result(), nil
}

// The transport adds the beta header only for a first-party upstream.
func TestAutoMode_TransportForwardsBetaFirstPartyOnly(t *testing.T) {
	for _, firstParty := range []bool{true, false} {
		rt := &recordingRT{}
		tr := &ruleFlagTransport{inner: rt, forwardAnthropicHeaders: true, firstParty: firstParty}
		ctx := typ.WithAnthropicInboundHeaders(context.Background(), typ.AnthropicInboundHeaders{Betas: []string{betaDangerousToolUse}})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.invalid/v1/messages", http.NoBody)
		_, err := tr.RoundTrip(req)
		require.NoError(t, err)
		if firstParty {
			assert.Equal(t, betaDangerousToolUse, rt.req.Header.Get("anthropic-beta"))
		} else {
			assert.Empty(t, rt.req.Header.Get("anthropic-beta"))
		}
	}
}

// First-party generic path: with the beta forwarded, the gate keeps the field.
func TestAutoMode_GenericFirstPartyGateKeepsField(t *testing.T) {
	var up []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)

	body := autoModeBody(newSafeguards)
	var req protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal([]byte(body), &req))
	ctx := typ.WithClaudeCodeClientHints(context.Background(), typ.ClaudeCodeClientHints{BodyExtras: typ.ExtractClaudeCodeBodyExtras([]byte(body))})
	// Simulate what withForwardedBetas attaches for a first-party host.
	ctx = typ.WithForwardedAnthropicBetas(ctx, []string{betaDangerousToolUse})
	c := newTestAPIKeyAnthropicClient(t, srv.URL)
	_, err := c.BetaMessagesNew(ctx, req.BetaMessageNewParams)
	require.NoError(t, err)
	assert.JSONEq(t, newSafeguards, gjson.GetBytes(up, "safeguards").Raw)
}

func TestAutoModeSafeguards_ContextExposure(t *testing.T) {
	got := typ.ParseAutoModeSafeguards(json.RawMessage(newSafeguards))
	require.Len(t, got, 1)
	assert.Equal(t, typ.SafeguardDangerousToolUse, got[0].Type)
	assert.JSONEq(t, `{"transcript":"x"}`, string(got[0].ClassifierContext))

	old := typ.ParseAutoModeSafeguards(json.RawMessage(oldSafeguards))
	require.Len(t, old, 1)
	assert.Equal(t, typ.SafeguardAutoMode, old[0].Type)
	assert.Empty(t, old[0].ClassifierContext)

	other := typ.ParseAutoModeSafeguards(json.RawMessage(`[{"type":"future_type"}]`))
	require.Len(t, other, 1, "unknown types are kept")
	assert.Equal(t, "future_type", other[0].Type)
	assert.Nil(t, typ.ParseAutoModeSafeguards(nil))
	ctx := typ.WithAutoModeSafeguards(context.Background(), json.RawMessage(newSafeguards))
	assert.Equal(t, got, typ.GetAutoModeSafeguards(ctx))
}
