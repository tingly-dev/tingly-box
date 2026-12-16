package pii

import "strings"

// luhnValid reports whether digits (ASCII '0'-'9' only) passes the Luhn
// checksum used by payment card numbers.
func luhnValid(digits string) bool {
	if len(digits) == 0 {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// cnResidentIDWeights and cnResidentIDCodes implement the GB 11643-1999
// checksum for the 18-digit PRC resident ID number: a weighted sum of the
// first 17 digits mod 11 indexes into a fixed check-code table.
var cnResidentIDWeights = [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}

const cnResidentIDCodes = "10X98765432"

func cnResidentIDValid(id string) bool {
	if len(id) != 18 {
		return false
	}
	sum := 0
	for i := 0; i < 17; i++ {
		c := id[i]
		if c < '0' || c > '9' {
			return false
		}
		sum += int(c-'0') * cnResidentIDWeights[i]
	}
	want := cnResidentIDCodes[sum%11]
	got := id[17]
	if got >= 'a' && got <= 'z' {
		got -= 'a' - 'A'
	}
	return got == want
}

// looksLikeDateYYYYMMDD is a loose sanity check used to reject resident-ID
// and similar matches whose embedded birth date is obviously not a date,
// which cuts down on checksum-coincidence false positives.
func looksLikeDateYYYYMMDD(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	year := s[0:4]
	month := s[4:6]
	day := s[6:8]
	return year >= "1900" && year <= "2029" && month >= "01" && month <= "12" && day >= "01" && day <= "31"
}

// hasMinDistinctChars rejects obviously-degenerate matches like
// "AKIAXXXXXXXXXXXXXXXX" or "ghp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" —
// placeholder text that happens to fit a secret's shape and character set
// but, unlike a real key, repeats the same handful of characters throughout.
// Real keys are generated from a wide alphabet and clear this easily; this
// is cheaper and more honest than a full entropy estimate for that purpose.
func hasMinDistinctChars(s string, min int) bool {
	seen := make(map[rune]struct{}, min)
	for _, r := range s {
		seen[r] = struct{}{}
		if len(seen) >= min {
			return true
		}
	}
	return false
}

func stripNonDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}
