package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Exercise TB's request converter, Google SDK serialization, envelope and SDK
// response parsing together without contacting a real account or upstream.
func TestAntigravityProtocolToolRoundTrip(t *testing.T) {
	var req openai.ChatCompletionNewParams
	if err := json.Unmarshal([]byte(`{"model":"test","messages":[{"role":"assistant","tool_calls":[{"id":"call_a","type":"function","function":{"name":"lookup","arguments":"{\"n\":42}"}}]},{"role":"tool","tool_call_id":"call_a","content":"{\"n\":42}"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	model, contents, config := request.ConvertOpenAIToGoogleRequest(&req, 100)
	fake := &fakeRoundTripper{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":2,"totalTokenCount":11}}}`)),
	}}
	transport := &antigravityRoundTripper{RoundTripper: fake, project: "test-project"}
	c, err := newGoogleClientFromHTTPClient(&typ.Provider{APIBase: "https://example.invalid", Token: "test-token"}, &http.Client{Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.client.Models.GenerateContent(context.Background(), model, contents, config)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text() != "done" || resp.UsageMetadata == nil || resp.UsageMetadata.TotalTokenCount != 11 {
		t.Fatalf("response = %#v", resp)
	}
	for _, want := range []string{`"functionResponse":`, `"id":"call_a"`, `"name":"lookup"`, `"response":{"n":42}`, `"requestType":"agent"`} {
		if !strings.Contains(string(fake.body), want) {
			t.Errorf("missing %s in %s", want, fake.body)
		}
	}
}
