//go:build windows

package session

import "os"

// processAlive reports whether pid names a process; Windows has no start
// time to tell a reused pid apart.
func processAlive(pid int, _ string) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}

// processStart is not known on Windows.
func processStart(int) string { return "" }
