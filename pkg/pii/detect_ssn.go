package pii

func init() {
	registerRegex(TypeUSSSN, `\b\d{3}-\d{2}-\d{4}\b`, func(match string) bool {
		area, group, serial := match[0:3], match[4:6], match[7:11]
		if area == "000" || area == "666" || area >= "900" {
			return false
		}
		if group == "00" {
			return false
		}
		return serial != "0000"
	})
}
