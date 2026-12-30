// Package utils holds the small text and file helpers Projects' packages
// share. Keep it to small helpers that know nothing of Projects: anything about
// projects, threads or the coordinator belongs with them.
package utils

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Short is the first 8 characters of an ID, the way logs and messages show it.
func Short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ShortIDs is ids as Short shows each, comma-separated.
func ShortIDs(ids []string) string {
	var s []string
	for _, id := range ids {
		s = append(s, Short(id))
	}
	return strings.Join(s, ", ")
}

// Clip trims s and cuts it to n runes, marking a cut with "…".
func Clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// FirstLine is the first line of s, trimmed and cut to n runes with "…".
func FirstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// JSONString is v as JSON, or empty when v is nil or does not marshal.
func JSONString(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes s a lowercase slug of letters, digits and dashes, at most
// 32 bytes; empty input becomes "thread".
func Slugify(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	if s == "" {
		s = "thread"
	}
	return s
}
