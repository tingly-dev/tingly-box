package pii

func init() {
	// Current PRC passport number formats: ordinary ("E"), official ("S"/"D"),
	// or diplomatic ("P")/public-affairs electronic ("G"), each followed by
	// 8 digits.
	registerRegex(TypeCNPassport, `\b[EeSsDdGgPp]\d{8}\b`, nil)
}
