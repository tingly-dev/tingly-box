package protocoltest

import (
	"encoding/json"
	"testing"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestGrokNativeEndpoints(t *testing.T) {
	for _, api := range []protocol.APIType{protocol.TypeOpenAIChat, protocol.TypeOpenAIResponses} {
		t.Run(string(api), func(t *testing.T) {
			env := NewTestEnv(t)
			defer env.Close()
			s := flagScenario()
			flags := typ.RuleFlags{GrokCLIVersion: "2.0.0"}
			env.setupRouteCore(api, api, s, &flags, func(p *typ.Provider) {
				p.AuthType = ai.AuthTypeOAuth
				p.Token = ""
				p.OAuthDetail = &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "grok-token"}
				p.OpenAIEndpointMode = ai.OpenAIEndpointModeForIssuer(ai.IssuerXAI)
			})
			model := env.findRouteModel(api, api, s.Name)
			endpoint, other := EndpointChat, EndpointResponses
			if api == protocol.TypeOpenAIResponses {
				endpoint, other = other, endpoint
			}
			for _, stream := range []bool{false, true} {
				path, body := flagBaseRequest(api, model, stream)
				if api == protocol.TypeOpenAIResponses {
					var request map[string]any
					if err := json.Unmarshal(body, &request); err != nil {
						t.Fatal(err)
					}
					request["previous_response_id"] = "resp_previous"
					request["input"] = []map[string]any{{"type": "function_call_output", "call_id": "call_1", "output": "done"}}
					request["tools"] = []map[string]any{{"type": "function", "name": "lookup", "parameters": map[string]any{"type": "object"}}}
					body = mustMarshal(request)
				}
				result, err := env.dispatch(api, api, s.Name, path, body, nil, stream)
				if err != nil {
					t.Fatal(err)
				}
				if result.HTTPStatus != 200 {
					t.Fatalf("status=%d body=%s", result.HTTPStatus, result.RawBody)
				}
				up := env.virtual.LastRequest(endpoint)
				if up == nil {
					t.Fatalf("no request on native %s", endpoint)
				}
				if env.virtual.EndpointHits(other) != 0 {
					t.Errorf("request incorrectly used %s", other)
				}
				if up.Headers.Get("x-grok-client-version") != "2.0.0" || up.Headers.Get("User-Agent") != "grok-shell/2.0.0" || up.Headers.Get("Authorization") != "Bearer grok-token" {
					t.Errorf("lost Grok identity: %+v", up.Headers)
				}
				var sent map[string]any
				if err := json.Unmarshal(up.Body, &sent); err != nil {
					t.Fatal(err)
				}
				if api == protocol.TypeOpenAIResponses {
					if sent["previous_response_id"] != "resp_previous" {
						t.Errorf("lost Responses continuation: %+v", sent)
					}
					if _, ok := sent["input"]; !ok {
						t.Error("Responses input was lost")
					}
					if _, ok := sent["messages"]; ok {
						t.Error("Responses was downgraded to Chat")
					}
				}
			}
			if env.virtual.EndpointHits(endpoint) != 2 {
				t.Errorf("native hits=%d, want 2", env.virtual.EndpointHits(endpoint))
			}
		})
	}
}
