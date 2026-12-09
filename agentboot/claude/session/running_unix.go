//go:build !windows

package session

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// processAlive reports whether pid is a running process and, where the system
// says when a process started (Linux), the one that started at procStart:
// Claude Code writes the start time from /proc/<pid>/stat, so a pid reused by
// another process does not match.
func processAlive(pid int, procStart string) bool {
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	if procStart == "" {
		return true
	}
	start := processStart(pid)
	return start == "" || start == procStart
}

// processStart is pid's start time in clock ticks since boot (field 22 of
// /proc/<pid>/stat), or "" where there is no /proc.
func processStart(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return ""
	}
	// The command name (field 2) is in parentheses and may hold spaces.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return ""
	}
	fields := strings.Fields(s[i+1:])
	// fields[0] is field 3 (state), so field 22 is fields[19].
	if len(fields) < 20 {
		return ""
	}
	return fields[19]
}
