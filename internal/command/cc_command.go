package command

import (
	"fmt"
	"strings"
)

// CCmdKong is the removed `cc` command. Claude Code is launched with
// `tingly-box profile default` (the main settings) or `tingly-box profile
// <name>`; `cc` only says which, so old scripts and habits find the way.
type CCmdKong struct {
	Args []string `kong:"arg,optional,passthrough='all',help='Ignored: cc has been removed'"`
}

func (c *CCmdKong) Run() error {
	return fmt.Errorf("'tingly-box cc' has been removed; use: %s", ccRemovedHint(c.Args))
}

// ccRemovedHint is the profile command that does what `cc args...` did:
// --profile names the profile (default: the main settings), --port stays a
// tingly-box flag, everything else goes to Claude Code.
func ccRemovedHint(args []string) string {
	profile, port := defaultProfile, ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "--profile" || a == "--port") && i+1 < len(args):
			if a == "--profile" {
				profile = args[i+1]
			} else {
				port = args[i+1]
			}
			i++
		case strings.HasPrefix(a, "--profile="):
			profile = strings.TrimPrefix(a, "--profile=")
		case strings.HasPrefix(a, "--port="):
			port = strings.TrimPrefix(a, "--port=")
		default:
			rest = append(rest, a)
		}
	}
	cmd := []string{"tingly-box", "profile"}
	if port != "" {
		cmd = append(cmd, "--port", port)
	}
	cmd = append(cmd, profile)
	for _, a := range rest {
		cmd = append(cmd, shellQuote(a))
	}
	return strings.Join(cmd, " ")
}

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@,+%", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
