package mutate

import (
	"sync"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/spii"
)

var (
	defaultAnonymizerOnce sync.Once
	defaultAnonymizer     *spii.Anonymizer
)

// resolveAnonymizer returns an when set; otherwise a shared random-alias
// anonymizer (spii's default configuration cannot fail), so callers without a
// configured key keep the legacy per-request random aliases.
func resolveAnonymizer(an *spii.Anonymizer) *spii.Anonymizer {
	if an != nil {
		return an
	}
	defaultAnonymizerOnce.Do(func() {
		a, err := spii.New()
		if err != nil {
			panic(err) // unreachable: default options are always valid
		}
		defaultAnonymizer = a
	})
	return defaultAnonymizer
}

// anonymize replaces detected PII in text with aliases from an (one detection
// pass) and records them in mapping. With a keyed anonymizer the aliases are
// stable across requests, so a re-sent conversation prefix stays byte-identical
// and the upstream prompt cache keeps hitting.
func anonymize(an *spii.Anonymizer, text string, mapping *spii.Mapping) (string, bool) {
	out, changed, err := resolveAnonymizer(an).Anonymize(text, mapping)
	if err != nil {
		logrus.WithError(err).Warn("Guardrails: PII anonymize failed; text left unchanged")
		return text, false
	}
	return out, changed
}

// anonymizeValue is anonymize for a decoded JSON value (e.g. tool_use input).
func anonymizeValue(an *spii.Anonymizer, value interface{}, mapping *spii.Mapping) (interface{}, bool) {
	out, changed, err := resolveAnonymizer(an).AnonymizeValue(value, mapping)
	if err != nil {
		logrus.WithError(err).Warn("Guardrails: PII anonymize failed; value left unchanged")
		return value, false
	}
	return out, changed
}

// RestoreSensitiveValue restores every alias recorded in mapping inside a
// decoded JSON value (e.g. a tool_use input). Restoring depends only on the
// mapping, not on how the aliases were generated.
func RestoreSensitiveValue(value interface{}, mapping *spii.Mapping) (interface{}, bool) {
	return resolveAnonymizer(nil).RestoreValue(value, mapping)
}
