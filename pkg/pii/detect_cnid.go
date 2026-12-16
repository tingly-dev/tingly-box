package pii

func init() {
	registerRegex(TypeCNResidentID, `\b\d{17}[\dXx]\b`, func(match string) bool {
		if !cnResidentIDValid(match) {
			return false
		}
		return looksLikeDateYYYYMMDD(match[6:14])
	})
}
