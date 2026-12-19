package thinking

import (
	"slices"
	"testing"
)

func TestParseLevels(t *testing.T) {
	cases := map[string][]Level{
		"":                         nil,
		"  ":                       nil,
		"high,low":                 {LevelLow, LevelHigh},
		" MAX , low,low,bad value": {LevelLow, LevelMax},
		"off,minimal,xhigh":        {LevelOff, LevelMinimal, LevelXHigh},
		// Vendor levels order on the ladder; custom ones follow in input order.
		"ultra,turbo,none,low,deep-2": {LevelNone, LevelLow, LevelUltra, "turbo", "deep-2"},
		"bad value":                   nil,
	}
	for in, want := range cases {
		if got := ParseLevels(in); !slices.Equal(got, want) {
			t.Errorf("ParseLevels(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestIsLevelToken(t *testing.T) {
	for _, ok := range []string{"low", "ultra", "deep-2", "x_1"} {
		if !IsLevelToken(ok) {
			t.Errorf("%q should be a valid level", ok)
		}
	}
	for _, bad := range []string{"", "Low", "-low", "two words", "a,b", "abcdefghijabcdefghijabcdefghijabc"} {
		if IsLevelToken(bad) {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestClamp(t *testing.T) {
	lowHighMax := []Level{LevelLow, LevelHigh, LevelMax}
	withOff := []Level{LevelOff, LevelMedium}
	withNone := []Level{LevelNone, LevelLow, LevelUltra}
	offOnly := []Level{LevelOff}
	custom := []Level{LevelLow, "turbo"}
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
		{LevelUltra, lowHighMax, LevelMax},
		// Nothing at or below: step up.
		{LevelMinimal, lowHighMax, LevelLow},
		{LevelLow, withOff, LevelMedium},
		{LevelMax, withNone, LevelLow},
		{LevelXHigh, []Level{LevelUltra}, LevelUltra},
		// Off / none: kept, swapped for the other, or thinking is mandatory.
		{LevelOff, withOff, LevelOff},
		{LevelOff, withNone, LevelNone},
		{LevelNone, withOff, LevelOff},
		{LevelOff, lowHighMax, LevelLow},
		{LevelNone, lowHighMax, LevelLow},
		// Only off allowed: any level turns thinking off.
		{LevelHigh, offOnly, LevelOff},
		// Custom levels: exact match only, never a clamp target.
		{"turbo", custom, "turbo"},
		{"hyper", custom, "hyper"},
		{LevelHigh, custom, LevelLow},
		{LevelHigh, []Level{"turbo"}, LevelHigh},
	}
	for _, c := range cases {
		if got := Clamp(c.level, c.set); got != c.want {
			t.Errorf("Clamp(%q, %v) = %q, want %q", c.level, c.set, got, c.want)
		}
	}
}
