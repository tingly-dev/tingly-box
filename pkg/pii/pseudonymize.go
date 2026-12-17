// Package pii reversibly pseudonymizes the PII and secrets that
// github.com/tingly-dev/spii detects: each match is replaced with a stable
// alias token recorded in a Mapping, so the real value can be restored
// later. The detection itself — what counts as PII or a secret — lives in
// spii; this package only does the substitute/restore and the per-request
// bookkeeping that makes it reversible.
package pii

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/tingly-dev/spii"
)

// AliasTokenPrefix marks every token this package emits in place of
// detected PII/secrets. It has no overlap with guardrails/core's
// "TINGLY_CRED_" prefix for manually registered credentials: the two
// mechanisms coexist and restoration only ever scans for its own prefix.
const AliasTokenPrefix = "TINGLY_PII_"

// Mapping tracks the real-value <-> alias-token substitutions made across
// one conversation, so the same real value always gets the same alias
// (stable across turns) and either direction can be looked up later to
// restore it. The zero value is not usable; call NewMapping.
type Mapping struct {
	AliasToReal map[string]string `json:"alias_to_real,omitempty"`
	RealToAlias map[string]string `json:"real_to_alias,omitempty"`
}

// NewMapping returns an empty, ready-to-use Mapping.
func NewMapping() *Mapping {
	return &Mapping{AliasToReal: make(map[string]string), RealToAlias: make(map[string]string)}
}

// MayContainAlias is a cheap pre-check: a text with no alias prefix at all
// cannot need restoring, so Restore can skip the map walk entirely.
func MayContainAlias(text string) bool {
	return text != "" && strings.Contains(text, AliasTokenPrefix)
}

func (m *Mapping) aliasFor(typ spii.EntityType, real string) string {
	if alias, ok := m.RealToAlias[real]; ok {
		return alias
	}
	alias := newAliasToken(typ)
	m.RealToAlias[real] = alias
	m.AliasToReal[alias] = real
	return alias
}

func newAliasToken(typ spii.EntityType) string {
	buf := make([]byte, 12)
	// crypto/rand.Read on the standard reader never returns an error; a
	// fallback here would only mask a broken entropy source.
	_, _ = rand.Read(buf)
	return AliasTokenPrefix + string(typ) + "_" + strings.ToUpper(hex.EncodeToString(buf))
}

// Anonymize detects PII/secrets in text (see spii.Detect) and replaces each
// match with a stable alias token recorded in mapping, so the same real
// value maps to the same alias everywhere it recurs in this conversation.
// It reports whether text was changed.
func Anonymize(text string, mapping *Mapping, types ...spii.EntityType) (string, bool) {
	if text == "" || mapping == nil {
		return text, false
	}
	matches := spii.Detect(text, types...)
	if len(matches) == 0 {
		return text, false
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, m := range matches {
		b.WriteString(text[last:m.Start])
		b.WriteString(mapping.aliasFor(m.Type, m.Value))
		last = m.End
	}
	b.WriteString(text[last:])
	return b.String(), true
}

// Restore replaces every alias token Anonymize produced in text with the
// real value it stands for. Aliases are matched longest-first so one
// alias can never be a prefix-match inside another.
func Restore(text string, mapping *Mapping) (string, bool) {
	if text == "" || mapping == nil || len(mapping.AliasToReal) == 0 || !MayContainAlias(text) {
		return text, false
	}
	aliases := make([]string, 0, len(mapping.AliasToReal))
	for alias := range mapping.AliasToReal {
		aliases = append(aliases, alias)
	}
	sort.Slice(aliases, func(i, j int) bool { return len(aliases[i]) > len(aliases[j]) })

	replaced := text
	changed := false
	for _, alias := range aliases {
		real := mapping.AliasToReal[alias]
		if alias == "" || real == "" {
			continue
		}
		if strings.Contains(replaced, alias) {
			replaced = strings.ReplaceAll(replaced, alias, real)
			changed = true
		}
	}
	return replaced, changed
}

// AnonymizeValue walks a decoded JSON-like value (string, []interface{},
// map[string]interface{}; anything else is returned unchanged) and
// anonymizes every string it finds, such as tool-call arguments.
func AnonymizeValue(value interface{}, mapping *Mapping, types ...spii.EntityType) (interface{}, bool) {
	switch typed := value.(type) {
	case string:
		return Anonymize(typed, mapping, types...)
	case []interface{}:
		next := make([]interface{}, len(typed))
		changed := false
		for i := range typed {
			v, ok := AnonymizeValue(typed[i], mapping, types...)
			next[i] = v
			changed = changed || ok
		}
		if !changed {
			return value, false
		}
		return next, true
	case map[string]interface{}:
		next := make(map[string]interface{}, len(typed))
		changed := false
		for key, item := range typed {
			v, ok := AnonymizeValue(item, mapping, types...)
			next[key] = v
			changed = changed || ok
		}
		if !changed {
			return value, false
		}
		return next, true
	default:
		return value, false
	}
}

// RestoreValue is AnonymizeValue's inverse: it walks the same shapes and
// restores every alias token back to its real value.
func RestoreValue(value interface{}, mapping *Mapping) (interface{}, bool) {
	switch typed := value.(type) {
	case string:
		return Restore(typed, mapping)
	case []interface{}:
		next := make([]interface{}, len(typed))
		changed := false
		for i := range typed {
			v, ok := RestoreValue(typed[i], mapping)
			next[i] = v
			changed = changed || ok
		}
		if !changed {
			return value, false
		}
		return next, true
	case map[string]interface{}:
		next := make(map[string]interface{}, len(typed))
		changed := false
		for key, item := range typed {
			v, ok := RestoreValue(item, mapping)
			next[key] = v
			changed = changed || ok
		}
		if !changed {
			return value, false
		}
		return next, true
	default:
		return value, false
	}
}
