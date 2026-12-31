package protocoltest

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tingly-dev/spii"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// newBlockToolUseGuardrails returns an active runtime that blocks every
// response-side tool call and allows everything else.
func newBlockToolUseGuardrails() *guardrails.Guardrails {
	return &guardrails.Guardrails{
		Policy: guardrailsPolicyFunc(func(_ context.Context, input guardrailscore.Input) (guardrailscore.Result, error) {
			if input.Direction == guardrailscore.DirectionResponse && input.Content.Command != nil {
				return guardrailscore.Result{
					Verdict: guardrailscore.VerdictBlock,
					Reasons: []guardrailscore.PolicyResult{{
						PolicyID: "protocoltest-block-tool-use",
						Verdict:  guardrailscore.VerdictBlock,
						Reason:   "tool use denied by test policy",
					}},
				}, nil
			}
			return guardrailscore.Result{Verdict: guardrailscore.VerdictAllow}, nil
		}),
		HasActivePolicies: true,
	}
}

// TestGuardrailsBlocksToolUse pins that a blocked response tool_use never
// reaches an Anthropic client, whichever provider protocol served it.
func TestGuardrailsBlocksToolUse(t *testing.T) {
	t.Parallel()

	for _, source := range anthropicSources {
		for _, target := range guardrailsTargets {
			for _, streaming := range []bool{false, true} {
				source, target, streaming := source, target, streaming
				t.Run(fmt.Sprintf("%s->%s/stream=%v", source, target, streaming), func(t *testing.T) {
					t.Parallel()

					env := NewTestEnv(t, NewTestEnvOptionWithGuardrails(newBlockToolUseGuardrails()))
					scenario := ToolUseScenario()
					if streaming {
						scenario = StreamingToolUseScenario()
					}
					env.SetupRoute(source, target, scenario)
					model := env.findRouteModel(source, target, scenario.Name)
					path, body := buildRequest(source, model, streaming)

					status, raw := sendRaw(t, env, path, body)
					checkCase(t, t.Name(), blockedToolUseFailures(status, raw), "client response:\n"+raw)
				})
			}
		}
	}
}

// TestGuardrailsRestoresSensitiveAliasAnthropic pins that an auto-detected
// sensitive value masked on the way upstream comes back to the client as the
// real value in a non-stream response, not as the alias token.
func TestGuardrailsRestoresSensitiveAliasAnthropic(t *testing.T) {
	t.Parallel()

	// An email address: masking is auto-detection-driven, not keyed off a
	// registered credential, so any pii-shaped string exercises the path.
	const email = "alice@protocoltest.test"
	for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
		source := source
		t.Run(string(source), func(t *testing.T) {
			t.Parallel()

			runtime := &guardrails.Guardrails{
				Policy: guardrailsPolicyFunc(func(context.Context, guardrailscore.Input) (guardrailscore.Result, error) {
					return guardrailscore.Result{Verdict: guardrailscore.VerdictAllow}, nil
				}),
				HasActivePolicies: true, // The mask stage only runs while guardrails are active (pipeline/request.go).
			}
			env := NewTestEnv(t, NewTestEnvOptionWithGuardrails(runtime))

			scenario := Scenario{
				Name: "sensitive_restore",
				MockResponses: map[ResponseFormat]MockResponseBuilder{
					FormatAnthropic: {
						NonStreamFor: func(request []byte) (int, []byte) {
							alias := extractSensitiveAlias(request)
							return http.StatusOK, mustMarshal(map[string]any{
								"id": "msg-sensitive", "type": "message", "role": "assistant",
								"content": []map[string]any{{"type": "text", "text": "key is " + alias}},
								"model":   "provider-model", "stop_reason": "end_turn", "stop_sequence": nil,
								"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
							})
						},
					},
				},
			}
			env.SetupRoute(source, source, scenario)
			model := env.findRouteModel(source, source, scenario.Name)
			path, body := buildRequest(source, model, false)
			// The alias is only produced once the request actually carries
			// the sensitive value and request-side guardrails mask it.
			body = bytes.Replace(body, []byte("What is the capital of France?"), []byte("use "+email), 1)

			status, raw := sendRaw(t, env, path, body)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			upstream := string(env.virtual.LastRequest(EndpointAnthropic).Body)
			if strings.Contains(upstream, email) {
				t.Fatalf("sensitive value reached upstream unmasked:\n%s", upstream)
			}
			if !strings.Contains(upstream, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias missing upstream: %s", upstream)
			}
			if strings.Contains(raw, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias leaked to client:\n%s", raw)
			}
			if !strings.Contains(raw, email) {
				t.Fatalf("sensitive value was not restored:\n%s", raw)
			}
		})
	}
}

// TestGuardrailsRestoresSensitiveAliasAPIKey is the same round-trip as
// TestGuardrailsRestoresSensitiveAliasAnthropic for a secret-shaped value
// instead of pii, since detection and pseudonymization treat every
// spii.EntityType alike.
func TestGuardrailsRestoresSensitiveAliasAPIKey(t *testing.T) {
	t.Parallel()

	// AWS's own documented example access key id (used throughout AWS's docs
	// and gitleaks' own fixtures): secret-shaped enough to trip spii's AWS
	// access-key detector without being a real credential.
	const apiKey = "AKIAIOSFODNN7EXAMPLE"
	for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
		source := source
		t.Run(string(source), func(t *testing.T) {
			t.Parallel()

			runtime := &guardrails.Guardrails{
				Policy: guardrailsPolicyFunc(func(context.Context, guardrailscore.Input) (guardrailscore.Result, error) {
					return guardrailscore.Result{Verdict: guardrailscore.VerdictAllow}, nil
				}),
				HasActivePolicies: true, // The mask stage only runs while guardrails are active (pipeline/request.go).
			}
			env := NewTestEnv(t, NewTestEnvOptionWithGuardrails(runtime))

			scenario := Scenario{
				Name: "sensitive_restore_api_key",
				MockResponses: map[ResponseFormat]MockResponseBuilder{
					FormatAnthropic: {
						NonStreamFor: func(request []byte) (int, []byte) {
							alias := extractSensitiveAlias(request)
							return http.StatusOK, mustMarshal(map[string]any{
								"id": "msg-sensitive", "type": "message", "role": "assistant",
								"content": []map[string]any{{"type": "text", "text": "key is " + alias}},
								"model":   "provider-model", "stop_reason": "end_turn", "stop_sequence": nil,
								"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
							})
						},
					},
				},
			}
			env.SetupRoute(source, source, scenario)
			model := env.findRouteModel(source, source, scenario.Name)
			path, body := buildRequest(source, model, false)
			// The alias is only produced once the request actually carries
			// the sensitive value and request-side guardrails mask it.
			body = bytes.Replace(body, []byte("What is the capital of France?"), []byte("use "+apiKey), 1)

			status, raw := sendRaw(t, env, path, body)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			upstream := string(env.virtual.LastRequest(EndpointAnthropic).Body)
			if strings.Contains(upstream, apiKey) {
				t.Fatalf("sensitive value reached upstream unmasked:\n%s", upstream)
			}
			if !strings.Contains(upstream, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias missing upstream: %s", upstream)
			}
			if strings.Contains(raw, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias leaked to client:\n%s", raw)
			}
			if !strings.Contains(raw, apiKey) {
				t.Fatalf("sensitive value was not restored:\n%s", raw)
			}
		})
	}
}

// TestGuardrailsRestoresSensitiveAliasInToolCall is the same round-trip as
// TestGuardrailsRestoresSensitiveAliasAPIKey, except the model echoes the
// alias back inside a tool_use block's arguments instead of plain text --
// restoration walks tool_use input the same way it walks text content, so
// the real value must still reach the client there and never reach upstream.
func TestGuardrailsRestoresSensitiveAliasInToolCall(t *testing.T) {
	t.Parallel()

	const apiKey = "AKIAIOSFODNN7EXAMPLE"
	for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
		source := source
		t.Run(string(source), func(t *testing.T) {
			t.Parallel()

			runtime := &guardrails.Guardrails{
				Policy: guardrailsPolicyFunc(func(context.Context, guardrailscore.Input) (guardrailscore.Result, error) {
					return guardrailscore.Result{Verdict: guardrailscore.VerdictAllow}, nil
				}),
				HasActivePolicies: true, // The mask stage only runs while guardrails are active (pipeline/request.go).
			}
			env := NewTestEnv(t, NewTestEnvOptionWithGuardrails(runtime))

			scenario := Scenario{
				Name: "sensitive_restore_tool_call",
				MockResponses: map[ResponseFormat]MockResponseBuilder{
					FormatAnthropic: {
						NonStreamFor: func(request []byte) (int, []byte) {
							alias := extractSensitiveAlias(request)
							return http.StatusOK, mustMarshal(map[string]any{
								"id": "msg-sensitive-tool", "type": "message", "role": "assistant",
								"content": []map[string]any{{
									"type": "tool_use", "id": "toolu-sensitive", "name": "lookup_key",
									"input": map[string]any{"query": alias},
								}},
								"model": "provider-model", "stop_reason": "tool_use", "stop_sequence": nil,
								"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
							})
						},
					},
				},
			}
			env.SetupRoute(source, source, scenario)
			model := env.findRouteModel(source, source, scenario.Name)
			path, body := buildRequest(source, model, false)
			// The alias is only produced once the request actually carries
			// the sensitive value and request-side guardrails mask it.
			body = bytes.Replace(body, []byte("What is the capital of France?"), []byte("use "+apiKey), 1)

			status, raw := sendRaw(t, env, path, body)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			upstream := string(env.virtual.LastRequest(EndpointAnthropic).Body)
			if strings.Contains(upstream, apiKey) {
				t.Fatalf("sensitive value reached upstream unmasked:\n%s", upstream)
			}
			if !strings.Contains(upstream, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias missing upstream: %s", upstream)
			}
			if strings.Contains(raw, spii.AliasTokenPrefix) {
				t.Fatalf("sensitive alias leaked to client inside the tool call:\n%s", raw)
			}
			if !strings.Contains(raw, apiKey) {
				t.Fatalf("sensitive value was not restored inside the tool call:\n%s", raw)
			}
		})
	}
}
