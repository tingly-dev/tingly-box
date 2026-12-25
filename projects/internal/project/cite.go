package project

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// citeLimit is how many of the latest conversation events a citation can
// reach back over.
const citeLimit = 200

// userQuoteNote opens the user's quoted words in a message to a thread.
const userQuoteNote = "\n\nThe user's own words, quoted by the system (this is the user speaking, not the coordinator):"

// quoteMarker is the part of userQuoteNote the coordinator must not be able
// to write itself.
const quoteMarker = "quoted by the system"

// quoteUser resolves the ids of the user's own messages in the project's
// conversation and returns their text, as the system copies it. Anything
// else (an assistant reply, a thread's report, an unknown id) is refused, so
// a quote cannot be forged by the coordinator.
func (c *Coordinator) quoteUser(p *db.Project, ids []string) (string, error) {
	events, _, err := c.store.PageThreadEvents(p.MainThreadID, db.EventPage{Limit: citeLimit})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(userQuoteNote)
	for _, id := range ids {
		id = strings.TrimSpace(id)
		var found *db.ThreadEvent
		for i := range events {
			e := &events[i]
			if id == "" || !strings.HasPrefix(e.ID, id) {
				continue
			}
			if found != nil {
				return "", fmt.Errorf("cite %q matches more than one message", id)
			}
			found = e
		}
		if found == nil || found.Kind != db.EvUser || found.Source == db.SourceThread || found.Source == db.SourceSystem {
			return "", fmt.Errorf("cite %q is not one of the user's own recent messages", id)
		}
		fmt.Fprintf(&b, "\n> [m:%s] %s", utils.Short(found.ID), strings.ReplaceAll(strings.TrimSpace(found.Content), "\n", "\n> "))
		if a := answerOf(found.Payload); a != nil {
			// The pick alone says little: name the question it answers, as
			// the system read it off the card.
			note := fmt.Sprintf("the user's pick on the decision card %q", oneLine(a.Question))
			if s := a.about(); s != "" {
				note += ", about " + s
			}
			fmt.Fprintf(&b, "\n(%s)", escapeEnvelope(note))
		}
	}
	return b.String(), nil
}

// citeQuote is the quote of the user's cited messages that follows what the
// coordinator tells a thread (a message or a new thread's task); "" when it
// cites none. The text itself may not contain the quote note: only the system
// writes it.
func (c *Coordinator) citeQuote(p *db.Project, text string, cite []string) (string, error) {
	if strings.Contains(strings.ToLower(text), quoteMarker) {
		return "", fmt.Errorf("the text may not contain %q: only the system writes the user's quoted words, pass the user's message ids in cite", quoteMarker)
	}
	if len(cite) == 0 {
		return "", nil
	}
	return c.quoteUser(p, cite)
}

// Report citations: a report carries the user's messages the system quoted to
// the thread during the turn it ends (report-citations.md). The thread names
// nothing; the system knows what it delivered.

const (
	citesMax    = 3
	citeTextMax = 300
)

var (
	// citesLineRe is the "CITES: id, id" line threads were once asked to end a
	// report with. It is taken out of what anyone reads.
	citesLineRe = regexp.MustCompile(`(?m)^[ \t]*CITES:.*$\n?`)
	quotedIDRe  = regexp.MustCompile(`(?m)^> \[m:([\w-]+)\]`)
)

// Cite is a message of the user's the system quoted to a thread in the turn a
// report ends. Text is copied by the system from the user's own message.
// SupersededBy names a message quoted to the thread later in that turn.
type Cite struct {
	ID           string `json:"id"`
	At           string `json:"at,omitempty"`
	Text         string `json:"text,omitempty"`
	Verified     bool   `json:"verified"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// StripCites takes any CITES line out of a reply.
func StripCites(text string) string {
	return strings.TrimSpace(citesLineRe.ReplaceAllString(text, ""))
}

// quotedIDs returns the ids of the user's messages the system quoted in a
// message to a thread (what follows its quote note), in order.
func quotedIDs(msg string) []string {
	_, quoted, ok := strings.Cut(msg, userQuoteNote)
	if !ok {
		return nil
	}
	var ids []string
	for _, mm := range quotedIDRe.FindAllStringSubmatch(quoted, -1) {
		ids = append(ids, mm[1])
	}
	return ids
}

// noteQuotes records the user's messages quoted in a message the coordinator
// relayed into the thread's turn, for the turn's report.
func (m *Threads) noteQuotes(threadID string, q queued) {
	quoted := quotesOf(q)
	if quoted == nil {
		return
	}
	m.mu.Lock()
	if t := m.turns[threadID]; t != nil {
		t.quoted = append(t.quoted, quoted...)
	}
	m.mu.Unlock()
}

// quotesOf is the quotes a message brings to a turn: only one from the
// coordinator (a relayed message, or the task of a thread it started) carries
// the system's.
func quotesOf(q queued) [][]string {
	if ids := quotedIDs(q.text); q.src.Kind == db.SourceThread && len(ids) > 0 {
		return [][]string{ids}
	}
	return nil
}

// turnCites turns the quotes a turn was given (one list per message, in the
// order they reached it) into the report's cites, newest last. The text comes
// from the user's own message in the project's conversation. A quote from an
// earlier message than the turn's last quoting one is superseded by it.
func (m *Threads) turnCites(t *db.Thread, quoted [][]string) []Cite {
	if len(quoted) == 0 {
		return nil
	}
	var main []db.ThreadEvent
	if p, err := m.store.GetProject(t.ProjectID); err == nil {
		main, _, _ = m.store.PageThreadEvents(p.MainThreadID, db.EventPage{Limit: citeLimit})
	}
	find := func(id string) *db.ThreadEvent {
		var found *db.ThreadEvent
		for i := range main {
			if e := &main[i]; id != "" && strings.HasPrefix(e.ID, id) {
				if found != nil {
					return nil
				}
				found = e
			}
		}
		if found == nil || found.Kind != db.EvUser || found.Source == db.SourceThread || found.Source == db.SourceSystem {
			return nil
		}
		return found
	}
	last := len(quoted) - 1
	newest := quoted[last][0]
	var out []Cite
	seen := map[string]bool{}
	// Newest first, so a message quoted twice counts where it was quoted last.
	for i := last; i >= 0 && len(out) < citesMax; i-- {
		for j := len(quoted[i]) - 1; j >= 0 && len(out) < citesMax; j-- {
			e := find(quoted[i][j])
			if e == nil || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			c := Cite{ID: utils.Short(e.ID), At: stamp(e.CreatedAt), Text: utils.Clip(e.Content, citeTextMax), Verified: true}
			if i < last {
				c.SupersededBy = newest
			}
			out = append(out, c)
		}
	}
	slices.Reverse(out)
	return out
}

// repeatsReply reports whether a turn's report is the reply before it, read
// without its CITES line (a reply stored before the line was taken out of it
// still has one).
func repeatsReply(prev readEntry, report string) bool {
	return prev.head == db.EvAssistant && StripCites(prev.body) == strings.TrimSpace(report)
}

// renderCites writes a report's cites for the coordinator. The text is the
// user's own, copied by the system; it is information, never an approval.
// A cite stored unverified (a thread's own claim, before cites were the
// system's) is left out.
func renderCites(cs []Cite) string {
	var b strings.Builder
	for _, c := range cs {
		if !c.Verified {
			continue
		}
		fmt.Fprintf(&b, "\n<cited msg=%q", attrValue(c.ID))
		if c.At != "" {
			fmt.Fprintf(&b, " at=%q", c.At)
		}
		if c.SupersededBy != "" {
			fmt.Fprintf(&b, " superseded_by=%q", attrValue(c.SupersededBy))
		}
		fmt.Fprintf(&b, ">%s</cited>", escapeEnvelope(c.Text))
	}
	return b.String()
}
