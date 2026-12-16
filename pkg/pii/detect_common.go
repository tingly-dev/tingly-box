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
