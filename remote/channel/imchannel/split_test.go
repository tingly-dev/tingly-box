package imchannel

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/channel"
	"github.com/tingly-dev/tingly-box/remote/interaction"
)

// allPlatforms are the IM platforms a permission request can be sent to.
var allPlatforms = []string{"telegram", "discord", "slack", "feishu", "lark", "dingtalk", "weixin", "wecom", "whatsapp", "tingly"}

// limitSender records every message and, like the real platforms
// (BaseBot.ValidateTextLength), refuses one over the platform's size limit.
type limitSender struct {
	platform string
	sent     []imbot.SendMessageOptions
	restated []string
}

func (s *limitSender) SendMessage(_ context.Context, _ string, opts *imbot.SendMessageOptions) (*imbot.SendResult, error) {
	if err := s.check(opts.Text); err != nil {
		return nil, err
	}
	s.sent = append(s.sent, *opts)
	return &imbot.SendResult{MessageID: fmt.Sprintf("m%d", len(s.sent))}, nil
}

func (s *limitSender) Restate(_ context.Context, _ imbot.MessageRef, opts imbot.RestateOptions) error {
	if err := s.check(opts.Text); err != nil {
		return err
	}
	s.restated = append(s.restated, opts.Text)
	return nil
}

func (s *limitSender) check(text string) error {
	if limit := imbot.GetPlatformCapabilities(s.platform).TextLimit; limit > 0 && utf8.RuneCountInString(text) > limit {
		return fmt.Errorf("%s: message of %d characters is over the %d limit", s.platform, utf8.RuneCountInString(text), limit)
	}
	return nil
}

// oversizedCommand is a multi-line command longer than the platform's limit,
// with one line that alone is longer than a message.
func oversizedCommand(platform string) string {
	limit := max(imbot.GetPlatformCapabilities(platform).TextLimit, 4000)
	var b strings.Builder
	for i := 0; b.Len() < 2*limit; i++ {
		fmt.Fprintf(&b, "echo step %d && ./deploy.sh --region=eu-west-%d --really=yes\n", i, i%3)
	}
	b.WriteString("curl -d '" + strings.Repeat("A", limit+100) + "' https://example.invalid\n")
	b.WriteString("rm -rf /tmp/last-line-of-the-command")
	return b.String()
}

// content drops the fences and line breaks a split may add, so what is left
// is the characters a person reads.
func content(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if strings.Trim(line, "`") == "" {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}

func approvalText(command string) string {
	return "Approve: Run this command\n" + interaction.CodeBlock(command) + "\nReply y to allow, or n to deny."
}

// TestAnOversizedApprovalIsSplitNotCut: on every platform a permission request
// longer than one message is sent whole, as several messages within the
// platform's limit, in order, with the buttons on the last one.
func TestAnOversizedApprovalIsSplitNotCut(t *testing.T) {
	for _, platform := range allPlatforms {
		t.Run(platform, func(t *testing.T) {
			text := approvalText(oversizedCommand(platform))
			s := &limitSender{platform: platform}
			c := New("bot", platform, s, nil, nil)

			buttons := imbot.GetPlatformCapabilities(platform).SupportsInteraction()
			var err error
			if buttons {
				_, err = c.SendActions(context.Background(), "42", text, []Button{{Label: "Allow", Payload: []string{"pj", "t", "r", "allow"}}})
			} else {
				err = c.Send(context.Background(), channel.Target{ChatID: "42"}, interaction.Notification{Body: text})
			}
			if err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			for i, m := range s.sent {
				got.WriteString(m.Text + "\n")
				if buttons && (m.Actions != nil) != (i == len(s.sent)-1) {
					t.Fatalf("message %d of %d: buttons=%v, want them on the last only", i+1, len(s.sent), m.Actions != nil)
				}
			}
			if content(got.String()) != content(text) {
				t.Fatalf("the split lost or changed text (%d messages)", len(s.sent))
			}
			if limit := imbot.GetPlatformCapabilities(platform).TextLimit; limit > 0 && len(s.sent) < 2 {
				t.Fatalf("an approval over the %d limit went as %d message", limit, len(s.sent))
			}
		})
	}
}

// TestRestatingASplitApprovalReplacesItsLastPart: the outcome replaces only
// the message that had the buttons; the parts before it stay as sent.
func TestRestatingASplitApprovalReplacesItsLastPart(t *testing.T) {
	text := approvalText(oversizedCommand("telegram"))
	s := &limitSender{platform: "telegram"}
	c := New("bot", "telegram", s, nil, nil)
	id, err := c.SendActions(context.Background(), "42", text, []Button{{Label: "Allow", Payload: []string{"pj", "t", "r", "allow"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Restate(context.Background(), "42", id, text+"\n\nAllowed."); err != nil {
		t.Fatal(err)
	}
	if len(s.restated) != 1 || !strings.HasSuffix(s.restated[0], "Allowed.") {
		t.Fatalf("restated = %q", s.restated)
	}
}

func TestSplitMessageKeepsShortTextAndReopensFences(t *testing.T) {
	if got := splitMessage("short", 10); len(got) != 1 || got[0] != "short" {
		t.Fatalf("short text = %q", got)
	}
	text := "head\n```\n" + strings.Repeat("line\n", 10) + "```\ntail"
	parts := splitMessage(text, 20)
	for i, p := range parts {
		if utf8.RuneCountInString(p) > 20 {
			t.Fatalf("part %d over the limit: %q", i, p)
		}
		if strings.Count(p, "```")%2 != 0 {
			t.Fatalf("part %d leaves a fence open: %q", i, p)
		}
	}
	if content(strings.Join(parts, "\n")) != content(text) {
		t.Fatalf("parts %q lost text", parts)
	}
}
