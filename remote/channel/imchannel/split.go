package imchannel

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/imbot"
)

// A message longer than its platform allows is refused whole by the platform
// (BaseBot.ValidateTextLength), so nothing would reach the chat. A permission
// request must arrive whole — never cut or folded — so every send here splits
// such a message into several within the limit, in order, with any buttons on
// the last: the person reads the whole command before the buttons appear
// (.design/imbot-output.md, "Permission requests are never shortened").
// A message within the limit is sent unchanged.

// textLimit is the platform's message size limit in characters, 0 for none.
func textLimit(platform string) int {
	return imbot.GetPlatformCapabilities(platform).TextLimit
}

// sendSplit sends opts to chatID, split by splitMessage, and returns the last
// message's result. Only the last message carries opts' controls.
func sendSplit(ctx context.Context, sender Sender, platform, chatID string, opts *imbot.SendMessageOptions) (*imbot.SendResult, error) {
	parts := splitMessage(opts.Text, textLimit(platform))
	for i, part := range parts[:len(parts)-1] {
		lead := *opts
		lead.Text, lead.Actions, lead.Media = part, nil, nil
		if i > 0 {
			lead.ReplyTo = ""
		}
		if _, hasMarkup := opts.Metadata["replyMarkup"]; hasMarkup {
			lead.Metadata = make(map[string]interface{}, len(opts.Metadata))
			for k, v := range opts.Metadata {
				if k != "replyMarkup" {
					lead.Metadata[k] = v
				}
			}
		}
		if _, err := sender.SendMessage(ctx, chatID, &lead); err != nil {
			return nil, err
		}
	}
	last := *opts
	last.Text = parts[len(parts)-1]
	if len(parts) > 1 {
		last.ReplyTo = ""
	}
	return sender.SendMessage(ctx, chatID, &last)
}

// restateText is what restating a message sent with sendSplit puts in its
// last message: the earlier parts stay as they were sent.
func restateText(platform, text string) string {
	parts := splitMessage(text, textLimit(platform))
	return parts[len(parts)-1]
}

// splitMessage splits text into parts of at most limit characters, at line
// breaks where it can. A part that ends inside a fenced code block closes the
// fence, and the next part reopens it, so each part renders on its own. Apart
// from those fences, the parts put together are text: nothing is dropped. A
// line longer than a part is broken where the part is full. limit <= 0 means
// no limit.
func splitMessage(text string, limit int) []string {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return []string{text}
	}
	var (
		out     []string
		cur     strings.Builder
		curLen  int    // characters in cur
		lead    int    // characters of cur that are a reopened fence
		fence   string // the open fence, "" outside a code block
		closing = func(f string) int {
			if f == "" {
				return 0
			}
			return 1 + len(f) // "\n" + fence
		}
	)
	flush := func() {
		s := cur.String()
		if fence != "" {
			if !strings.HasSuffix(s, "\n") {
				s += "\n"
			}
			s += fence
		}
		out = append(out, s)
		cur.Reset()
		curLen, lead = 0, 0
		if fence != "" {
			cur.WriteString(fence + "\n")
			curLen, lead = len(fence)+1, len(fence)+1
		}
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		if line == "" {
			continue
		}
		next := fenceAfter(fence, line)
		n := utf8.RuneCountInString(line)
		if curLen+n+closing(next) > limit && curLen > lead {
			flush()
		}
		if curLen+n+closing(next) <= limit {
			cur.WriteString(line)
			curLen += n
			fence = next
			continue
		}
		// One line longer than a whole part: break it where each part is full.
		runes := []rune(line)
		for len(runes) > 0 {
			room := max(limit-curLen-closing(fence), 1)
			take := min(room, len(runes))
			cur.WriteString(string(runes[:take]))
			curLen += take
			runes = runes[take:]
			if len(runes) > 0 {
				flush()
			}
		}
		fence = next
	}
	if curLen > lead {
		out = append(out, cur.String())
	}
	return out
}

// fenceAfter is the open code fence after line, given the one open before it:
// a line starting with three or more backticks opens a block, and a line of
// at least as many backticks and nothing else closes it.
func fenceAfter(open, line string) string {
	t := strings.TrimSpace(line)
	ticks := len(t) - len(strings.TrimLeft(t, "`"))
	switch {
	case open == "" && ticks >= 3:
		return t[:ticks]
	case open != "" && ticks >= len(open) && ticks == len(t):
		return ""
	}
	return open
}
