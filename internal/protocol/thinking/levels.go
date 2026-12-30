package thinking

import (
	"regexp"
	"slices"
	"strings"
)

// Vendor levels outside the effort ladder of thinking.go. They are valid
// thinking_levels members (and pass through verbatim) but have no budget:
//   - LevelNone is OpenAI's reasoning_effort "none" (gpt-5.1+): the model runs
//     without reasoning, sent as the literal value. LevelOff instead strips the
//     thinking parameters, which works on every vendor.
//   - LevelUltra is the level above max that Codex models advertise.
const (
	LevelNone  Level = "none"
	LevelUltra Level = "ultra"
)

// Ladder lists every level the gateway can order, lowest first: the two
// "no thinking" levels, then the effort levels the vendors use (OpenAI none
// to max, Codex ultra, Anthropic low to max, Gemini minimal to xhigh). A set
// containing LevelOff or LevelNone means thinking can be turned off; a set
// without either marks thinking as mandatory.
//
// Sets may also hold custom levels (any IsLevelToken value off this list):
// they pass through verbatim and are never clamped to or from.
var Ladder = []Level{LevelOff, LevelNone, LevelMinimal, LevelLow, LevelMedium, LevelHigh, LevelXHigh, LevelMax, LevelUltra}

// noThinkingRungs is how many Ladder entries (from the bottom) mean "no
// thinking": LevelOff and LevelNone.
const noThinkingRungs = 2

// IsLadderLevel reports whether level is one of Ladder's values.
func IsLadderLevel(level Level) bool { return slices.Contains(Ladder, level) }

var levelToken = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// IsLevelToken reports whether s is a valid level value: a ladder level or a
// custom one (lowercase letters, digits, "-" and "_", at most 32 characters).
func IsLevelToken(s string) bool { return levelToken.MatchString(s) }

// ParseLevels reads a comma-separated level list (the stored form of the
// thinking_levels rule flag): see NormalizeLevels. Empty input gives nil.
func ParseLevels(csv string) []Level {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	return NormalizeLevels(strings.Split(csv, ","))
}

// NormalizeLevels lowercases and trims a level list, drops invalid tokens and
// duplicates, and orders it: ladder levels in ladder order, then custom
// levels in the order given. nil when nothing valid remains.
func NormalizeLevels(levels []Level) []Level {
	seen := map[Level]bool{}
	var custom []Level
	for _, raw := range levels {
		l := strings.ToLower(strings.TrimSpace(raw))
		if !IsLevelToken(l) || seen[l] {
			continue
		}
		seen[l] = true
		if !IsLadderLevel(l) {
			custom = append(custom, l)
		}
	}
	var out []Level
	for _, l := range Ladder {
		if seen[l] {
			out = append(out, l)
		}
	}
	return append(out, custom...)
}

// Clamp maps a requested level onto an allowed set:
//   - empty set, the default "" level, or a level already in the set:
//     unchanged;
//   - a "no thinking" level (off / none): the other one when allowed, else the
//     lowest allowed thinking level (thinking is mandatory on this route);
//   - a thinking level on the ladder: the nearest allowed ladder level at or
//     below it, else the nearest above, else an allowed "no thinking" level;
//   - a custom level not in the set: unchanged (nothing to compare it with).
//
// Custom levels in the set are only ever chosen by exact match.
func Clamp(level Level, set []Level) Level {
	if len(set) == 0 || level == LevelDefault || slices.Contains(set, level) {
		return level
	}
	idx := slices.Index(Ladder, level)
	if idx < 0 {
		return level
	}
	allowed := func(i int) bool { return slices.Contains(set, Ladder[i]) }
	noThinking := func() (Level, bool) {
		for i := range noThinkingRungs {
			if allowed(i) {
				return Ladder[i], true
			}
		}
		return "", false
	}
	if idx < noThinkingRungs {
		if l, ok := noThinking(); ok {
			return l
		}
		for i := noThinkingRungs; i < len(Ladder); i++ {
			if allowed(i) {
				return Ladder[i]
			}
		}
		return level
	}
	for i := idx; i >= noThinkingRungs; i-- {
		if allowed(i) {
			return Ladder[i]
		}
	}
	for i := idx + 1; i < len(Ladder); i++ {
		if allowed(i) {
			return Ladder[i]
		}
	}
	if l, ok := noThinking(); ok {
		return l
	}
	return level
}
