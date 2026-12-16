package pii

// registry holds every built-in detector, in a fixed order so overlapping
// matches (e.g. a JWT substring that also looks like a generic token) are
// resolved deterministically: first registered wins a byte range.
var registry []Detector

func register(d Detector) {
	registry = append(registry, d)
}

// Detect runs every registered detector over text and returns all matches,
// ordered by Start. When types is non-empty, only those entity types are
// checked. Overlapping matches are pruned: a later detector's match is
// dropped if it overlaps a byte range an earlier detector already claimed.
func Detect(text string, types ...EntityType) []Match {
	var want map[EntityType]bool
	if len(types) > 0 {
		want = make(map[EntityType]bool, len(types))
		for _, t := range types {
			want[t] = true
		}
	}

	var claimed []Match
	for _, d := range registry {
		if want != nil && !want[d.Type()] {
			continue
		}
		for _, m := range d.Detect(text) {
			if overlapsAny(claimed, m) {
				continue
			}
			claimed = append(claimed, m)
		}
	}

	sortMatches(claimed)
	return claimed
}

func overlapsAny(existing []Match, m Match) bool {
	for _, e := range existing {
		if m.Start < e.End && e.Start < m.End {
			return true
		}
	}
	return false
}

func sortMatches(matches []Match) {
	for i := 1; i < len(matches); i++ {
		for j := i; j > 0 && matches[j-1].Start > matches[j].Start; j-- {
			matches[j-1], matches[j] = matches[j], matches[j-1]
		}
	}
}
