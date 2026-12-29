package mutate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/spii"
)

// testKey is a fixed HMAC key used by the determinism tests.
var testKey = []byte("unit-test-pii-alias-key")

// samplePII is text that contains several different detectable entity types.
const samplePII = "contact alice.smith@acme-corp.com from 198.51.100.23 " +
	"using AKIAIOSFODNN7EXAMPLE and token ghp_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789"

func freshMapping() *spii.Mapping { return spii.NewMapping() }

// TestStableAliasTokenFormat verifies the token keeps spii's shape
// (TINGLY_PII_<TYPE>_<24 hex>) so existing regexes/logs keep working.
func TestStableAliasTokenFormat(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	tok := StableAliasToken(spii.TypeEmail, "alice@example.com")
	wantPrefix := spii.AliasTokenPrefix + string(spii.TypeEmail) + "_"
	if !strings.HasPrefix(tok, wantPrefix) {
		t.Fatalf("token %q missing prefix %q", tok, wantPrefix)
	}
	hexPart := strings.TrimPrefix(tok, wantPrefix)
	if len(hexPart) != aliasDigestBytes*2 {
		t.Fatalf("hex suffix %q len=%d, want %d", hexPart, len(hexPart), aliasDigestBytes*2)
	}
	if _, err := hex.DecodeString(hexPart); err != nil {
		t.Fatalf("hex suffix %q not hex: %v", hexPart, err)
	}
}

// TestStableAliasIsPureHMAC proves the token depends only on (key,type,value)
// — i.e. it is identical across processes/restarts with the same persisted key,
// with no hidden per-process state.
func TestStableAliasIsPureHMAC(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	mac := hmac.New(sha256.New, testKey)
	mac.Write([]byte(aliasDomain))
	mac.Write([]byte(string(spii.TypeIPAddress)))
	mac.Write([]byte{0})
	mac.Write([]byte("198.51.100.23"))
	want := spii.AliasTokenPrefix + string(spii.TypeIPAddress) + "_" +
		strings.ToUpper(hex.EncodeToString(mac.Sum(nil)[:aliasDigestBytes]))

	if got := StableAliasToken(spii.TypeIPAddress, "198.51.100.23"); got != want {
		t.Fatalf("StableAliasToken=%q want %q", got, want)
	}
}

// TestSameValueSameAliasAcrossFreshMappings simulates two turns of a
// conversation, each with its own per-request Mapping: the masked output must
// be byte-identical so the upstream prefix cache is not invalidated.
func TestSameValueSameAliasAcrossFreshMappings(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	out1, changed1 := anonymizeStable(samplePII, freshMapping())
	out2, changed2 := anonymizeStable(samplePII, freshMapping())

	if !changed1 || !changed2 {
		t.Fatalf("expected masking to occur: changed1=%v changed2=%v", changed1, changed2)
	}
	if out1 != out2 {
		t.Fatalf("masked output differs across fresh mappings:\n t1=%q\n t2=%q", out1, out2)
	}
	if !strings.Contains(out1, spii.AliasTokenPrefix+"EMAIL_") {
		t.Fatalf("expected an EMAIL alias in %q", out1)
	}
}

// TestDifferentValuesDifferentAliases ensures distinct inputs map to distinct
// tokens (no accidental collisions from truncation).
func TestDifferentValuesDifferentAliases(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	a := StableAliasToken(spii.TypeEmail, "alice@example.com")
	b := StableAliasToken(spii.TypeEmail, "bob@example.com")
	if a == b {
		t.Fatalf("distinct emails produced identical alias %q", a)
	}
	// Different key must change the token (documents that the key must be
	// stable across restarts for cache stability).
	SetAliasKey([]byte("another-key"))
	c := StableAliasToken(spii.TypeEmail, "alice@example.com")
	if a == c {
		t.Fatalf("alias unchanged after key change: %q", a)
	}
}

// TestIdempotentReMask verifies masking an already-masked payload is a fixed
// point: no alias is re-detected or re-masked (no growth, no loop).
func TestIdempotentReMask(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	out1, _ := anonymizeStable(samplePII, freshMapping())

	// Same mapping: must be a fixed point.
	out2, changed2 := anonymizeStable(out1, freshMapping())
	if changed2 {
		t.Fatalf("re-masking an already-masked string changed it:\n in=%q\n out=%q", out1, out2)
	}
	if out2 != out1 {
		t.Fatalf("re-mask not stable:\n out1=%q\n out2=%q", out1, out2)
	}
}

// TestAliasTokenNotSelfDetected confirms spii does not flag its own alias
// tokens as PII (the guard against a masking loop).
func TestAliasTokenNotSelfDetected(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	tok := StableAliasToken(spii.TypeEmail, "alice@example.com")
	if matches := spii.Detect(tok); len(matches) != 0 {
		t.Fatalf("alias token %q was re-detected as PII: %+v", tok, matches)
	}
}

// TestNilKeyFallsBackToLegacyRandom documents safe fallback: without a key the
// helpers defer to spii (random aliases) and StableAliasToken returns "".
func TestNilKeyFallsBackToLegacyRandom(t *testing.T) {
	SetAliasKey(nil)
	defer SetAliasKey(nil)

	if got := StableAliasToken(spii.TypeEmail, "alice@example.com"); got != "" {
		t.Fatalf("expected empty token with nil key, got %q", got)
	}
	out, changed := anonymizeStable(samplePII, freshMapping())
	if !changed || !strings.Contains(out, spii.AliasTokenPrefix) {
		t.Fatalf("legacy masking should still run without a key; out=%q changed=%v", out, changed)
	}
}

// buildRequest returns an identical Anthropic v1 request whose system + user
// text contain PII. Two builds stand in for two turns of the same conversation.
func buildRequest() *anthropic.MessageNewParams {
	return &anthropic.MessageNewParams{
		Model:     "cc",
		MaxTokens: 16,
		System: []anthropic.TextBlockParam{
			{Text: "You are a helper. Admin: alice.smith@acme-corp.com. " + strings.Repeat("ctx ", 200)},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("server 198.51.100.23 key AKIAIOSFODNN7EXAMPLE")),
		},
	}
}

// TestMaskedRequestByteStableAcrossRuns is the end-to-end check that the fix
// achieves its goal without a second server instance: masking the *same* request
// twice (two fresh per-request mappings, as two turns would) produces an
// identical forwarded body — which is exactly what lets the upstream prefix
// cache keep hitting (~96% measured for a stable prefix vs ~0% when it churned).
func TestMaskedRequestByteStableAcrossRuns(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)

	marshal := func(req *anthropic.MessageNewParams) string {
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(b)
	}

	req1 := buildRequest()
	before := marshal(req1)
	if _, changed := MaskAnthropicV1RequestSensitive(req1, freshMapping()); !changed {
		t.Fatal("expected masking to change the request")
	}
	after1 := marshal(req1)

	req2 := buildRequest()
	if _, changed := MaskAnthropicV1RequestSensitive(req2, freshMapping()); !changed {
		t.Fatal("expected masking to change the request")
	}
	after2 := marshal(req2)

	if before == after1 {
		t.Fatal("request was not masked at all")
	}
	if !strings.Contains(after1, spii.AliasTokenPrefix+"EMAIL_") {
		t.Fatalf("masked body missing EMAIL alias")
	}
	if after1 != after2 {
		t.Fatalf("forwarded body not byte-stable across runs:\n run1=%s\n run2=%s", after1, after2)
	}
}

// TestAliasStableAcrossProcesses runs the alias derivation in a child process
// and confirms it equals the parent's value, proving cross-process/restart
// stability for a persisted key.
func TestAliasStableAcrossProcesses(t *testing.T) {
	SetAliasKey(testKey)
	defer SetAliasKey(nil)
	want := StableAliasToken(spii.TypeEmail, "alice@example.com")

	cmd := exec.Command(os.Args[0], "-test.run=TestAliasHelperProcess")
	cmd.Env = append(os.Environ(), "TB_ALIAS_HELPER=1", "TB_ALIAS_KEY=unit-test-pii-alias-key")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helper process failed: %v\n%s", err, out)
	}
	var got string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "ALIAS=") {
			got = strings.TrimPrefix(strings.TrimSpace(line), "ALIAS=")
		}
	}
	if got == "" {
		t.Fatalf("helper produced no alias; output:\n%s", out)
	}
	if got != want {
		t.Fatalf("cross-process alias mismatch: child=%q parent=%q", got, want)
	}
}

// TestAliasHelperProcess is the child side of TestAliasStableAcrossProcesses.
func TestAliasHelperProcess(t *testing.T) {
	if os.Getenv("TB_ALIAS_HELPER") != "1" {
		t.Skip("helper process only")
	}
	SetAliasKey([]byte(os.Getenv("TB_ALIAS_KEY")))
	os.Stdout.WriteString("ALIAS=" + StableAliasToken(spii.TypeEmail, "alice@example.com") + "\n")
	os.Exit(0)
}
