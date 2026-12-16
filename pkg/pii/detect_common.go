package pii

import "regexp"

// regexDetector finds every non-overlapping regex match and keeps the ones
// that pass validate (nil means "all matches pass").
type regexDetector struct {
	typ      EntityType
	pattern  *regexp.Regexp
	validate func(match string) bool
}

func (d *regexDetector) Type() EntityType { return d.typ }

func (d *regexDetector) Detect(text string) []Match {
	idx := d.pattern.FindAllStringIndex(text, -1)
	if idx == nil {
		return nil
	}
	matches := make([]Match, 0, len(idx))
	for _, pair := range idx {
		value := text[pair[0]:pair[1]]
		if d.validate != nil && !d.validate(value) {
			continue
		}
		matches = append(matches, Match{Type: d.typ, Value: value, Start: pair[0], End: pair[1]})
	}
	return matches
}

func registerRegex(typ EntityType, pattern string, validate func(string) bool) {
	register(&regexDetector{typ: typ, pattern: regexp.MustCompile(pattern), validate: validate})
}

// groupRegexDetector is for secrets with no distinctive prefix of their own
// (Mistral, Cohere, Fireworks' fw_, ...): the pattern's first capturing
// group is the secret span, everything else (a provider name keyword, a
// separator) is context required to keep an otherwise-opaque alnum blob
// from matching ordinary text.
type groupRegexDetector struct {
	typ     EntityType
	pattern *regexp.Regexp
}

func (d *groupRegexDetector) Type() EntityType { return d.typ }

func (d *groupRegexDetector) Detect(text string) []Match {
	idx := d.pattern.FindAllStringSubmatchIndex(text, -1)
	if idx == nil {
		return nil
	}
	matches := make([]Match, 0, len(idx))
	for _, pair := range idx {
		start, end := pair[2], pair[3]
		if start < 0 {
			continue
		}
		matches = append(matches, Match{Type: d.typ, Value: text[start:end], Start: start, End: end})
	}
	return matches
}

func registerGroupRegex(typ EntityType, pattern string) {
	register(&groupRegexDetector{typ: typ, pattern: regexp.MustCompile(pattern)})
}
