package coretest

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// LongReplies returns long agent replies for a platform: plain prose, and
// prose around a fenced code block, each about three times the platform's
// text limit, plus a single line of CJK and emoji with nowhere to break.
// Platform send tests use them to check that a long reply is
// delivered as several messages instead of refused.
func LongReplies(t *testing.T, platform core.Platform) map[string]string {
	t.Helper()
	limit := core.GetPlatformCapabilities(platform).TextLimit
	if limit <= 0 {
		t.Fatalf("%s declares no text limit", platform)
	}
	para := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 12) + "\n\n"
	var code strings.Builder
	for i := 0; code.Len() < limit*3; i++ {
		code.WriteString("    log.Printf(\"step %d: ")
		code.WriteString(strings.Repeat("z", i%50))
		code.WriteString("\", i)\n")
	}
	return map[string]string{
		"prose":             strings.Repeat(para, limit*3/len(para)+1),
		"one long cjk line": strings.Repeat("长回复不换行😀", limit*3/7+1),
		"code block":        "I changed the handler:\n\n```go\n" + code.String() + "```\n\nTests pass.",
	}
}

// AssertDelivered checks the chunks a platform actually sent for one long
// reply: more than one, each within the platform limit, none empty, and no
// chunk leaving a ``` fence open.
func AssertDelivered(t *testing.T, platform core.Platform, sent []string) {
	t.Helper()
	limit := core.GetPlatformCapabilities(platform).TextLimit
	if len(sent) < 2 {
		t.Fatalf("expected the reply in several messages, %d sent", len(sent))
	}
	for i, s := range sent {
		if s == "" {
			t.Fatalf("message %d is empty", i)
		}
		if n := utf8.RuneCountInString(s); n > limit {
			t.Fatalf("message %d has %d characters, over the %s limit %d", i, n, platform, limit)
		}
		fences := 0
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(strings.TrimLeft(line, " "), "```") {
				fences++
			}
		}
		if fences%2 != 0 {
			t.Fatalf("message %d leaves a code fence open", i)
		}
	}
}
