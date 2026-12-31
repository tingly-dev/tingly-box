package pipeline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/spii"
	guardrails "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsmutate "github.com/tingly-dev/tingly-box/internal/guardrails/mutate"
)

// maskGateReq builds an anthropic v1 request whose system + user text contain
// real-format PII (email, IPv4). Built by concatenation so no literal secret
// appears in source.
func maskGateReq() *anthropic.MessageNewParams {
	email := "admin" + "@" + "example" + ".com"
	ip := "198" + "." + "51" + "." + "100" + "." + "23"
	return &anthropic.MessageNewParams{
		Model:     "cc",
		MaxTokens: 16,
		System:    []anthropic.TextBlockParam{{Text: "Contact " + email + " for access."}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("Server at " + ip + "."))},
	}
}

func marshalReq(req *anthropic.MessageNewParams) string {
	b, err := json.Marshal(req)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// runGate drives processAnthropicRequest with a runtime whose activation state
// is set explicitly, using a spy applyMask backed by the real masker.
func runGate(t *testing.T, active bool, req *anthropic.MessageNewParams) (applyCalled bool) {
	t.Helper()
	rt := &guardrails.Guardrails{}
	rt.SetActivation(guardrailscore.Config{}, active)

	in := guardrailscore.Input{}
	in.State.SensitiveMask = spii.NewMapping()

	applyMask := func(m *spii.Mapping) (bool, bool) {
		applyCalled = true
		return guardrailsmutate.MaskAnthropicV1RequestSensitive(req, nil, m)
	}
	refresh := func(i guardrailscore.Input) guardrailscore.Input { return i }
	evaluate := func(context.Context, *guardrails.Guardrails, guardrailscore.Input) (ToolResultMutation, error) {
		return ToolResultMutation{}, nil
	}

	if err := processAnthropicRequest(context.Background(), rt, in, "anthropic_v1", refresh, evaluate, applyMask); err != nil {
		t.Fatalf("processAnthropicRequest: %v", err)
	}
	return applyCalled
}

// TestMaskSkippedWhenGuardrailsInactive is the regression for the reported bug:
// with every group/rule disabled (HasActivePolicies=false) the request must NOT
// be rewritten.
func TestMaskSkippedWhenGuardrailsInactive(t *testing.T) {
	req := maskGateReq()
	before := marshalReq(req)

	called := runGate(t, false, req)

	if called {
		t.Fatal("applyMask ran while guardrails were inactive; the PII mask stage must be skipped")
	}
	if after := marshalReq(req); after != before {
		t.Fatalf("request body changed while guardrails inactive:\n before=%s\n after =%s", before, after)
	}
	if strings.Contains(before, spii.AliasTokenPrefix) {
		t.Fatal("test setup broken: input already contains an alias token")
	}
}

// TestMaskRunsWhenGuardrailsActive confirms masking still runs unchanged when
// guardrails are active (>=1 enabled group with an enabled policy).
func TestMaskRunsWhenGuardrailsActive(t *testing.T) {
	req := maskGateReq()
	before := marshalReq(req)

	called := runGate(t, true, req)

	if !called {
		t.Fatal("applyMask was not called while guardrails were active")
	}
	after := marshalReq(req)
	if after == before {
		t.Fatal("request body was not rewritten while guardrails active")
	}
	if !strings.Contains(after, spii.AliasTokenPrefix) {
		t.Fatalf("masked body missing alias token: %s", after)
	}
}
