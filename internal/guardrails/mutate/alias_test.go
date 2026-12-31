package mutate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/spii"
)

// samplePII contains several different detectable entity types.
const samplePII = "contact alice.smith@acme-corp.com from 198.51.100.23 " +
	"using AKIAIOSFODNN7EXAMPLE and token ghp_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789"

func keyed(t *testing.T, key string, opts ...spii.Option) *spii.Anonymizer {
	t.Helper()
	an, err := spii.New(append([]spii.Option{spii.WithKey([]byte(key))}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return an
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Same value -> same alias across fresh per-request mappings (the prompt-cache
// property), and a different key gives different aliases.
func TestKeyedAliasStableAcrossFreshMappings(t *testing.T) {
	an := keyed(t, "k1")
	out1, c1 := anonymize(an, samplePII, spii.NewMapping())
	out2, c2 := anonymize(an, samplePII, spii.NewMapping())
	if !c1 || !c2 || out1 != out2 {
		t.Fatalf("not stable: %q vs %q", out1, out2)
	}
	if !strings.Contains(out1, spii.AliasTokenPrefix+"EMAIL_") {
		t.Fatalf("no EMAIL alias in %q", out1)
	}
	if other, _ := anonymize(keyed(t, "k2"), samplePII, spii.NewMapping()); other == out1 {
		t.Fatal("different keys produced the same aliases")
	}
}

// Without a configured anonymizer, masking still runs (random aliases).
func TestNilAnonymizerFallsBackToRandom(t *testing.T) {
	out1, c1 := anonymize(nil, samplePII, spii.NewMapping())
	out2, _ := anonymize(nil, samplePII, spii.NewMapping())
	if !c1 || !strings.Contains(out1, spii.AliasTokenPrefix) || out1 == out2 {
		t.Fatalf("expected random masking, got %q / %q", out1, out2)
	}
}

// Re-masking an already-masked string with a fresh mapping is a fixed point.
func TestIdempotentReMask(t *testing.T) {
	an := keyed(t, "k1")
	out1, _ := anonymize(an, samplePII, spii.NewMapping())
	out2, changed := anonymize(an, out1, spii.NewMapping()) // fresh mapping on purpose
	if changed || out2 != out1 {
		t.Fatalf("re-mask not a fixed point:\n%q\n%q", out1, out2)
	}
}

// The anonymizer's type filter is honoured (no seeding pass to bypass it).
func TestTypesFilterRespected(t *testing.T) {
	an := keyed(t, "k1", spii.WithTypes(spii.TypeEmail))
	m := spii.NewMapping()
	out, _ := anonymize(an, samplePII, m)
	if strings.Contains(out, "alice.smith@acme-corp.com") || !strings.Contains(out, "198.51.100.23") {
		t.Fatalf("filter not respected: %q", out)
	}
	if m.Len() != 1 {
		t.Fatalf("mapping has %d entries, want 1", m.Len())
	}
}

func turnV1(extra ...string) *anthropic.MessageNewParams {
	req := &anthropic.MessageNewParams{
		Model:     "cc",
		MaxTokens: 16,
		System:    []anthropic.TextBlockParam{{Text: "Admin: alice.smith@acme-corp.com. " + strings.Repeat("ctx ", 200)}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("server 198.51.100.23 key AKIAIOSFODNN7EXAMPLE")),
			anthropic.NewAssistantMessage(anthropic.ContentBlockParamUnion{OfToolUse: &anthropic.ToolUseBlockParam{
				ID: "t1", Name: "send", Input: map[string]any{"to": "bob@example.org", "n": 1}}}),
		},
	}
	for _, e := range extra {
		req.Messages = append(req.Messages, anthropic.NewUserMessage(anthropic.NewTextBlock(e)))
	}
	return req
}

func turnBeta(extra ...string) *anthropic.BetaMessageNewParams {
	req := &anthropic.BetaMessageNewParams{
		Model:     "cc",
		MaxTokens: 16,
		System:    []anthropic.BetaTextBlockParam{{Text: "Admin: alice.smith@acme-corp.com. " + strings.Repeat("ctx ", 200)}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock("server 198.51.100.23 key AKIAIOSFODNN7EXAMPLE")),
			anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: []anthropic.BetaContentBlockParamUnion{{OfToolUse: &anthropic.BetaToolUseBlockParam{
				ID: "t1", Name: "send", Input: map[string]any{"to": "bob@example.org", "n": 1}}}}}},
		},
	}
	for _, e := range extra {
		req.Messages = append(req.Messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(e)))
	}
	return req
}

// Two turns, each masked with its own fresh mapping: turn 2 re-sends turn 1's
// history plus a new message. The masked turn-1 prefix must survive byte for
// byte inside turn 2 (system, text blocks and tool_use input all aliased
// deterministically), which is what keeps the upstream prefix cache hitting.
func TestMaskedPrefixStableAcrossTurnsV1(t *testing.T) {
	an := keyed(t, "k1")
	t1, t2 := turnV1(), turnV1("also mail carol@example.net")
	if changed, _ := MaskAnthropicV1RequestSensitive(t1, an, spii.NewMapping()); !changed {
		t.Fatal("turn 1 not masked")
	}
	MaskAnthropicV1RequestSensitive(t2, an, spii.NewMapping())

	if marshal(t, t1.System) != marshal(t, t2.System) {
		t.Fatal("system prompt differs between turns")
	}
	if marshal(t, t1.Messages) != marshal(t, t2.Messages[:len(t1.Messages)]) {
		t.Fatalf("history prefix differs:\n%s\n%s", marshal(t, t1.Messages), marshal(t, t2.Messages[:len(t1.Messages)]))
	}
	body := marshal(t, t1)
	for _, leaked := range []string{"alice.smith@", "198.51.100.23", "AKIAIOSFODNN7EXAMPLE", "bob@example.org"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("%q leaked in masked body", leaked)
		}
	}
}

func TestMaskedPrefixStableAcrossTurnsBeta(t *testing.T) {
	an := keyed(t, "k1")
	t1, t2 := turnBeta(), turnBeta("also mail carol@example.net")
	if changed, _ := MaskAnthropicBetaRequestSensitive(t1, an, spii.NewMapping()); !changed {
		t.Fatal("turn 1 not masked")
	}
	MaskAnthropicBetaRequestSensitive(t2, an, spii.NewMapping())
	if marshal(t, t1.System) != marshal(t, t2.System) ||
		marshal(t, t1.Messages) != marshal(t, t2.Messages[:len(t1.Messages)]) {
		t.Fatal("beta prefix differs between turns")
	}
	if strings.Contains(marshal(t, t1), "bob@example.org") {
		t.Fatal("tool_use input leaked")
	}
}

// Masked tool_use input restores through the mapping (round trip).
func TestToolUseInputRoundTrip(t *testing.T) {
	an := keyed(t, "k1")
	m := spii.NewMapping()
	out, changed := anonymizeValue(an, map[string]any{"to": "bob@example.org", "n": 1}, m)
	if !changed {
		t.Fatal("not masked")
	}
	back, _ := spii.RestoreValue(out, m)
	if marshal(t, back) != marshal(t, map[string]any{"to": "bob@example.org", "n": 1}) {
		t.Fatalf("round trip: %v", back)
	}
}
