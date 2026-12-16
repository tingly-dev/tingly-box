package pii

import "strings"

func init() {
	// A run of digits, each optionally followed by one space or dash, 13-19
	// digits total. Not tied to one grouping style (4-4-4-4 vs Amex's
	// 4-6-5) because real-world spacing varies and a rigid group pattern
	// silently drops digits from groups it doesn't expect.
	registerRegex(TypeCreditCard,
		`\b\d(?:[ -]?\d){12,18}\b`,
		func(match string) bool {
			digits := strings.NewReplacer(" ", "", "-", "").Replace(match)
			if len(digits) < 13 || len(digits) > 19 {
				return false
			}
			return luhnValid(digits) && hasKnownCardPrefix(digits)
		},
	)
}

// hasKnownCardPrefix checks the issuer prefix ranges for the networks this
// detector targets, cutting down on Luhn-valid-by-coincidence false
// positives from arbitrary digit runs.
func hasKnownCardPrefix(digits string) bool {
	switch len(digits) {
	case 13:
		return digits[0] == '4' // Visa (old 13-digit form)
	case 15:
		return digits[0] == '3' && (digits[1] == '4' || digits[1] == '7') // Amex
	case 16:
		if digits[0] == '4' {
			return true // Visa
		}
		if digits[:2] >= "51" && digits[:2] <= "55" {
			return true // Mastercard (old range)
		}
		if digits[:4] >= "2221" && digits[:4] <= "2720" {
			return true // Mastercard (2017+ range)
		}
		if digits[:2] == "62" {
			return true // UnionPay
		}
		if digits[:4] == "6011" || digits[:2] == "65" {
			return true // Discover
		}
		if digits[:3] >= "644" && digits[:3] <= "649" {
			return true // Discover
		}
		return false
	case 19:
		return digits[:2] == "62" // UnionPay (19-digit form)
	default:
		return false
	}
}
