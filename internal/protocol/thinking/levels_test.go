package thinking

import (
	"slices"
	"testing"
)

func TestParseLevels(t *testing.T) {
	cases := map[string][]Level{
		"":                      nil,
		"  ":                    nil,
		"high,low":              {LevelLow, LevelHigh},
		" MAX , low,low,bogus ": {LevelLow, LevelMax},
		"off,minimal,xhigh":     {LevelOff, LevelMinimal, LevelXHigh},
		"bogus":                 nil,
	}
	for in, want := range cases {
		if got := ParseLevels(in); !slices.Equal(got, want) {
			t.Errorf("ParseLevels(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestClamp(t *testing.T) {
	lowHighMax := []Level{LevelLow, LevelHigh, LevelMax}
	withOff := []Level{LevelOff, LevelMedium}
	offOnly := []Level{LevelOff}
	cases := []struct {
		level Level
		set   []Level
		want  Level
	}{
		// No set: unchanged.
		{LevelXHigh, nil, LevelXHigh},
		{LevelOff, nil, LevelOff},
		// Default level is never touched.
		{LevelDefault, lowHighMax, LevelDefault},
		// Exact hits.
		{LevelHigh, lowHighMax, LevelHigh},
		// Nearest at or below.
		{LevelMedium, lowHighMax, LevelLow},
		{LevelXHigh, lowHighMax, LevelHigh},
		// Nothing at or below: step up.
		{LevelMinimal, lowHighMax, LevelLow},
		{LevelLow, withOff, LevelMedium},
		// Off allowed vs mandatory thinking.
		{LevelOff, withOff, LevelOff},
		{LevelOff, lowHighMax, LevelLow},
		// Only off allowed: any level turns thinking off.
		{LevelHigh, offOnly, LevelOff},
		// Unknown requested level: unchanged.
		{"ultra", lowHighMax, "ultra"},
	}
	for _, c := range cases {
		if got := Clamp(c.level, c.set); got != c.want {
			t.Errorf("Clamp(%q, %v) = %q, want %q", c.level, c.set, got, c.want)
		}
	}
}
