package pii

import "net"

func init() {
	registerRegex(TypeIPAddress, `\b\d{1,3}(?:\.\d{1,3}){3}\b`, func(match string) bool {
		ip := net.ParseIP(match)
		return ip != nil && ip.To4() != nil
	})
	registerRegex(TypeIPAddress, `\b(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}\b`, func(match string) bool {
		ip := net.ParseIP(match)
		return ip != nil && ip.To4() == nil
	})
}
