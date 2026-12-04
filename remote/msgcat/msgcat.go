// Package msgcat is the single source of every user-visible message the IM
// product layer sends: Remote's chat handler, approval prompts, scenario
// hooks, and the Projects relay. One key names one message; its English,
// Chinese and Russian text live together in catalog.go.
//
// It lives in Remote, not imbot: imbot is a generic transport library, and
// product copy (folders, projects, approvals, bot access) must not be part of
// it. imbot keeps only its own generic runtime defaults.
//
// Callers must not build user-visible text with their own literals or
// fmt.Sprintf: take the key and pass its arguments here. Logs and audit
// fields are not user-visible and stay out of the catalog.
//
// A message is written with fmt verbs (%s, %d, %v, %q). Every translation of a
// key must use the same verbs in the same order; the package's tests enforce
// that, that no key is missing a language, and that no key goes unused.
package msgcat

import (
	"fmt"
	"sort"
)

// Lang identifies a message language.
type Lang string

const (
	// EN is the default language.
	EN Lang = "en"
	// ZH is Simplified Chinese.
	ZH Lang = "zh"
	// RU is Russian.
	RU Lang = "ru"
)

// Key names one user-visible message.
type Key string

// translation holds one message in every supported language.
type translation struct {
	en string
	zh string
	ru string
}

// Text returns key's message in the default language, with args applied.
// A key without a catalog entry returns a visible marker rather than an empty
// string; tests fail on it before it can ship.
func Text(key Key, args ...any) string { return TextIn(EN, key, args...) }

// TextIn returns key's message in lang, falling back to English when lang is
// unknown. args are applied with fmt.Sprintf when any are given.
func TextIn(lang Lang, key Key, args ...any) string {
	tr, ok := catalog[key]
	if !ok {
		return "[missing message: " + string(key) + "]"
	}
	var tpl string
	switch lang {
	case ZH:
		tpl = tr.zh
	case RU:
		tpl = tr.ru
	default:
		tpl = tr.en
	}
	if len(args) == 0 {
		return tpl
	}
	return fmt.Sprintf(tpl, args...)
}

// Languages returns the supported languages, default first.
func Languages() []Lang { return []Lang{EN, ZH, RU} }

// Keys returns every catalog key, sorted. It exists for the package's tests
// and for tooling that audits coverage.
func Keys() []Key {
	keys := make([]Key, 0, len(catalog))
	for k := range catalog {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// Lookup returns the three texts of key. ok is false for an unknown key.
func Lookup(key Key) (en, zh, ru string, ok bool) {
	tr, ok := catalog[key]
	return tr.en, tr.zh, tr.ru, ok
}
