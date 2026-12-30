package agent

import (
	"slices"
	"testing"
)

func TestClaudeCodeTiersFromEnv(t *testing.T) {
	shared := ClaudeCodeTiersFromEnv(map[string]string{
		"ANTHROPIC_MODEL": "tingly/cc[1m]", "ANTHROPIC_DEFAULT_OPUS_MODEL": "tingly/cc[1m]",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "tingly/cc[1m]", "ANTHROPIC_DEFAULT_HAIKU_MODEL": "tingly/cc[1m]",
	})
	if !slices.Equal(shared, []ClaudeCodeTier{{Alias: "", Model: "tingly/cc"}}) {
		t.Fatalf("shared env = %+v, want one tier without the [1m] marker", shared)
	}

	split := ClaudeCodeTiersFromEnv(map[string]string{
		"ANTHROPIC_MODEL": "tingly/cc-default", "ANTHROPIC_DEFAULT_OPUS_MODEL": "tingly/cc-opus",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL": "tingly/cc-haiku",
	})
	want := []ClaudeCodeTier{{Alias: "", Model: "tingly/cc-default"}, {Alias: "opus", Model: "tingly/cc-opus"}, {Alias: "haiku", Model: "tingly/cc-haiku"}}
	if !slices.Equal(split, want) {
		t.Fatalf("split env = %+v, want %v (a tier missing from the env is left out)", split, want)
	}
}

func TestClaudeCodeTiersFromEnv_Fable(t *testing.T) {
	got := ClaudeCodeTiersFromEnv(map[string]string{
		"ANTHROPIC_MODEL": "tingly/cc-default", "ANTHROPIC_DEFAULT_FABLE_MODEL": "tingly/cc-fable",
	})
	want := []ClaudeCodeTier{{Alias: "", Model: "tingly/cc-default"}, {Alias: "fable", Model: "tingly/cc-fable"}}
	if !slices.Equal(got, want) {
		t.Fatalf("env = %+v, want %v", got, want)
	}
}

func TestClaudeCodeTiersFromEnv_NoDefaultModelFallsBackToSonnet(t *testing.T) {
	tiers := ClaudeCodeTiersFromEnv(map[string]string{
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "cc", "ANTHROPIC_DEFAULT_OPUS_MODEL": "cc",
	})
	if len(tiers) != 1 || tiers[0].Model != "cc" {
		t.Fatalf("tiers = %+v, want one tier on cc", tiers)
	}
}

func TestOmitFollowedDefaultModel(t *testing.T) {
	followed := map[string]string{"ANTHROPIC_MODEL": "cc", "ANTHROPIC_DEFAULT_SONNET_MODEL": "cc"}
	OmitFollowedDefaultModel(followed)
	if _, ok := followed["ANTHROPIC_MODEL"]; ok {
		t.Error("ANTHROPIC_MODEL kept although the sonnet slot follows it")
	}
	split := map[string]string{"ANTHROPIC_MODEL": "cc", "ANTHROPIC_DEFAULT_SONNET_MODEL": "sonnet"}
	OmitFollowedDefaultModel(split)
	if split["ANTHROPIC_MODEL"] != "cc" {
		t.Error("ANTHROPIC_MODEL dropped although the sonnet slot has its own model")
	}
}
