package pii

import (
	"strings"
	"testing"
)

func TestAnonymizeRestoreRoundTrip(t *testing.T) {
	mapping := NewMapping()
	original := "Email me at jane@example.com or call +1-415-555-0132."

	anonymized, changed := Anonymize(original, mapping)
	if !changed {
		t.Fatalf("expected Anonymize to report a change")
	}
	if anonymized == original {
		t.Fatalf("expected anonymized text to differ from original")
	}
	for _, real := range []string{"jane@example.com", "+1-415-555-0132"} {
		if strings.Contains(anonymized, real) {
			t.Errorf("anonymized text still contains real value %q", real)
		}
	}

	restored, changed := Restore(anonymized, mapping)
	if !changed {
		t.Fatalf("expected Restore to report a change")
	}
	if restored != original {
		t.Fatalf("round trip mismatch:\n got: %q\nwant: %q", restored, original)
	}
}

func TestAnonymizeStableAliasAcrossCalls(t *testing.T) {
	mapping := NewMapping()
	first, _ := Anonymize("contact jane@example.com", mapping)
	second, _ := Anonymize("reminder: jane@example.com again", mapping)

	aliasFirst := extractAlias(t, first)
	aliasSecond := extractAlias(t, second)
	if aliasFirst != aliasSecond {
		t.Fatalf("same real value got two different aliases: %q vs %q", aliasFirst, aliasSecond)
	}
}

func TestAnonymizeNoMatchesNoChange(t *testing.T) {
	mapping := NewMapping()
	text := "nothing sensitive in this sentence at all"
	got, changed := Anonymize(text, mapping)
	if changed || got != text {
		t.Fatalf("expected no change for text with no PII, got %q changed=%v", got, changed)
	}
}

func TestRestoreWithoutAliasPrefixIsNoop(t *testing.T) {
	mapping := NewMapping()
	mapping.AliasToReal["TINGLY_PII_EMAIL_DEADBEEF"] = "jane@example.com"
	text := "no alias tokens here"
	got, changed := Restore(text, mapping)
	if changed || got != text {
		t.Fatalf("expected no-op restore, got %q changed=%v", got, changed)
	}
}

func TestAnonymizeValueStructured(t *testing.T) {
	mapping := NewMapping()
	value := map[string]interface{}{
		"to": "jane@example.com",
		"cc": []interface{}{"john@example.com", "not an email"},
	}

	anonymized, changed := AnonymizeValue(value, mapping)
	if !changed {
		t.Fatalf("expected AnonymizeValue to report a change")
	}
	restored, changed := RestoreValue(anonymized, mapping)
	if !changed {
		t.Fatalf("expected RestoreValue to report a change")
	}

	restoredMap, ok := restored.(map[string]interface{})
	if !ok {
		t.Fatalf("expected restored value to be a map, got %T", restored)
	}
	if restoredMap["to"] != "jane@example.com" {
		t.Errorf("to: got %v, want jane@example.com", restoredMap["to"])
	}
	cc, ok := restoredMap["cc"].([]interface{})
	if !ok || len(cc) != 2 || cc[0] != "john@example.com" || cc[1] != "not an email" {
		t.Errorf("cc: got %v", restoredMap["cc"])
	}
}

func TestAliasTokenDistinctPerValue(t *testing.T) {
	mapping := NewMapping()
	text := "jane@example.com and john@example.com are both on the thread"
	anonymized, _ := Anonymize(text, mapping)
	if len(mapping.RealToAlias) != 2 {
		t.Fatalf("expected two distinct aliases, got %d: %v", len(mapping.RealToAlias), mapping.RealToAlias)
	}
	aliasJane := mapping.RealToAlias["jane@example.com"]
	aliasJohn := mapping.RealToAlias["john@example.com"]
	if aliasJane == aliasJohn {
		t.Fatalf("two different real values got the same alias: %q", aliasJane)
	}
	if !strings.Contains(anonymized, aliasJane) || !strings.Contains(anonymized, aliasJohn) {
		t.Fatalf("anonymized text missing an expected alias: %q", anonymized)
	}
}

func extractAlias(t *testing.T, text string) string {
	t.Helper()
	idx := strings.Index(text, AliasTokenPrefix)
	if idx < 0 {
		t.Fatalf("no alias token found in %q", text)
	}
	end := idx
	for end < len(text) && text[end] != ' ' {
		end++
	}
	return text[idx:end]
}
