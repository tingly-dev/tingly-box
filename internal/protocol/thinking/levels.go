package thinking

import (
	"slices"
	"strings"
)

// Ladder lists the thinking levels a model can accept, lowest first. LevelOff
// is a member: a set containing it means the model can run with thinking
// disabled; a set without it marks thinking as mandatory.
var Ladder = []Level{LevelOff, LevelMinimal, LevelLow, LevelMedium, LevelHigh, LevelXHigh, LevelMax}

// IsLadderLevel reports whether level is one of Ladder's values.
func IsLadderLevel(level Level) bool { return slices.Contains(Ladder, level) }

// ParseLevels reads a comma-separated level list (the stored form of the
// thinking_levels rule flag). Unknown values are dropped, duplicates removed,
// and the result is in ladder order. Empty input gives nil (no set).
func ParseLevels(csv string) []Level {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	seen := map[Level]bool{}
	for _, raw := range strings.Split(csv, ",") {
		seen[strings.ToLower(strings.TrimSpace(raw))] = true
	}
	return orderedLevels(seen)
}

// NormalizeLevels puts a level list into ladder order, dropping unknown values
// and duplicates. nil when nothing valid remains.
func NormalizeLevels(levels []Level) []Level {
	seen := map[Level]bool{}
	for _, l := range levels {
		seen[strings.ToLower(strings.TrimSpace(l))] = true
	}
	return orderedLevels(seen)
}

func orderedLevels(seen map[Level]bool) []Level {
	var out []Level
	for _, l := range Ladder {
		if seen[l] {
			out = append(out, l)
		}
	}
	return out
}

// Clamp maps a requested level onto an allowed set:
//   - empty set, or the default "" level: unchanged (no restriction);
//   - a thinking level: the nearest allowed thinking level at or below it, else
//     the nearest above; LevelOff when the set allows only LevelOff;
//   - LevelOff: unchanged when allowed, else the lowest allowed thinking level
//     (thinking is mandatory on this route).
//
// Unknown requested levels are returned unchanged: there is nothing on the
// ladder to compare them with.
func Clamp(level Level, set []Level) Level {
	if len(set) == 0 || level == LevelDefault {
		return level
	}
	allowed := map[Level]bool{}
	for _, l := range set {
		allowed[l] = true
	}
	if level == LevelOff {
		if allowed[LevelOff] {
			return LevelOff
		}
		for _, l := range Ladder[1:] {
			if allowed[l] {
				return l
			}
		}
		return level
	}
	idx := slices.Index(Ladder, level)
	if idx < 0 {
		return level
	}
	for i := idx; i >= 1; i-- {
		if allowed[Ladder[i]] {
			return Ladder[i]
		}
	}
	for i := idx + 1; i < len(Ladder); i++ {
		if allowed[Ladder[i]] {
			return Ladder[i]
		}
	}
	if allowed[LevelOff] {
		return LevelOff
	}
	return level
}
