package agent_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/tingly-dev/tingly-box/ai/agent"
)

func TestClaudeSettingsMergeEnv(t *testing.T) {
	p := agent.ClaudeSettingsPayload{Env: map[string]string{"URL": "new"}}
	base := map[string]any{"URL": "old", "STALE": "remove", "OTHER": true}
	for _, tc := range []struct {
		keys []string
		want map[string]any
	}{
		{nil, map[string]any{"URL": "new"}},
		{[]string{}, map[string]any{"URL": "new", "STALE": "remove", "OTHER": true}},
		{[]string{"STALE"}, map[string]any{"URL": "new", "OTHER": true}},
	} {
		if got := p.MergeEnv(base, tc.keys); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("keys %#v: got %#v, want %#v", tc.keys, got, tc.want)
		}
	}
	if base["URL"] != "old" || base["STALE"] != "remove" {
		t.Fatal("MergeEnv modified the input")
	}
}

func TestOpenCodeMergeInto(t *testing.T) {
	p := agent.OpenCodeConfigPayload{Provider: map[string]agent.OpenCodeProviderConfig{
		"example": {Name: "Example", NPM: "example-sdk", Models: map[string]agent.OpenCodeModel{"one": {Name: "One"}}},
	}}
	if got := p.MergeInto(nil)["$schema"]; got != agent.OpenCodeConfigSchema {
		t.Fatalf("default schema = %v", got)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"$schema":"custom","other":true,"provider":{"user":{"unknown":[42]},"example":{"old":true}}}`), &doc); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(p.MergeInto(doc))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"$schema":"custom","other":true,"provider":{"example":{"models":{"one":{"name":"One"}},"name":"Example","npm":"example-sdk"},"user":{"unknown":[42]}}}`
	if string(data) != want {
		t.Errorf("got %s, want %s", data, want)
	}
}

func TestOpenCodeMergeIntoTypedProviders(t *testing.T) {
	p := agent.OpenCodeConfigPayload{Provider: map[string]agent.OpenCodeProviderConfig{"new": {Name: "new"}}}
	existing := map[string]agent.OpenCodeProviderConfig{"user": {Name: "keep"}}
	doc := p.MergeInto(map[string]any{"provider": existing})
	got := doc["provider"].(map[string]agent.OpenCodeProviderConfig)
	if got["user"].Name != "keep" || got["new"].Name != "new" {
		t.Fatalf("unexpected providers: %v", got)
	}
}

func TestCodexChatGPTTokensOptionalFields(t *testing.T) {
	data, err := json.Marshal(agent.CodexChatGPTTokens{AccessToken: "a", RefreshToken: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"access_token":"a","refresh_token":"r"}` {
		t.Errorf("unexpected tokens JSON: %s", data)
	}
}
