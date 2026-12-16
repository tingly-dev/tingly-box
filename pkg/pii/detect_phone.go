package pii

func init() {
	// Order matters: the +86-prefixed and bare CN patterns are registered
	// before the generic international pattern so they claim the byte range
	// first (registry.Detect keeps the first detector to claim a range).
	registerRegex(TypePhoneCN, `\+86[-\s]?1[3-9]\d{9}\b`, nil)
	registerRegex(TypePhoneCN, `\b1[3-9]\d{9}\b`, nil)
	// Landline: 0 + 2-3 digit area code + 7-8 digit local number, e.g. 010-12345678.
	registerRegex(TypePhoneCN, `\b0\d{2,3}-\d{7,8}\b`, nil)

	// Generic E.164-ish international number: leading '+', country code,
	// 7-14 more digits, optional separators. Validated by digit count only
	// (8-15 digits total) to keep the regex itself simple.
	registerRegex(TypePhoneIntl, `\+[1-9]\d{0,3}(?:[-\s]?\d){6,13}\b`, func(match string) bool {
		digits := stripNonDigits(match)
		return len(digits) >= 8 && len(digits) <= 15
	})
}
