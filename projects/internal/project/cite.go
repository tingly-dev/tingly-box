package project

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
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
		fmt.Fprintf(&b, "\n> [m:%s] %s", short(found.ID), strings.ReplaceAll(strings.TrimSpace(found.Content), "\n", "\n> "))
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

// citedText is what the coordinator tells a thread (a message or a new
// thread's task) with the user's cited messages quoted after it. The text
// itself may not contain the quote note: only the system writes it.
func (c *Coordinator) citedText(p *db.Project, text string, cite []string) (string, error) {
	if strings.Contains(strings.ToLower(text), quoteMarker) {
		return "", fmt.Errorf("the text may not contain %q: only the system writes the user's quoted words, pass the user's message ids in cite", quoteMarker)
	}
	if len(cite) == 0 {
		return text, nil
	}
	quote, err := c.quoteUser(p, cite)
	if err != nil {
		return "", err
	}
	return text + quote, nil
}

// Report citations: a report may end with a "CITES: id, id" line naming the
// quoted user messages (the [m:id] marks) its work answers. The system, not
// the thread, decides what that line proves.

const (
	citesMax    = 3
	citeTextMax = 300
)

var (
	citesLineRe = regexp.MustCompile(`(?m)^[ \t]*CITES:[ \t]*(.+)$\n?`)
	quotedIDRe  = regexp.MustCompile(`(?m)^> \[m:([\w-]+)\]`)
)

// Cite is one of the user's messages a report says it answers. Text is copied
// by the system from the user's own message; a cite the system could not
// verify has an ID only.
type Cite struct {
	ID           string `json:"id"`
	At           string `json:"at,omitempty"`
	Text         string `json:"text,omitempty"`
	Verified     bool   `json:"verified"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// splitCites takes the CITES line out of a report and returns the ids it names.
func splitCites(text string) (string, []string) {
	var ids []string
	text = citesLineRe.ReplaceAllStringFunc(text, func(line string) string {
		line = strings.NewReplacer("[m:", " ", "m:", " ", "]", " ").Replace(strings.TrimPrefix(strings.TrimSpace(line), "CITES:"))
		ids = append(ids, regexp.MustCompile(`[\w-]+`).FindAllString(line, -1)...)
		return ""
	})
	return strings.TrimSpace(text), ids
}

// resolveCites checks the ids a report named. An id is verified only when the
// system quoted that message to this thread (its [m:id] mark follows the
// system's quote note in a relayed message) and it is still one of the user's
// own messages; the text then comes from that message, never from the thread.
// A cite is superseded when a later user message was quoted to the thread.
func (m *Threads) resolveCites(t *db.Thread, ids []string) []Cite {
	if len(ids) == 0 {
		return nil
	}
	var delivered []string
	if evs, err := m.store.ListThreadEvents(t.ID); err == nil {
		for _, e := range evs {
			if e.Kind != db.EvUser || e.Source != db.SourceThread {
				continue
			}
			if _, quoted, ok := strings.Cut(e.Content, userQuoteNote); ok {
				for _, mm := range quotedIDRe.FindAllStringSubmatch(quoted, -1) {
					delivered = append(delivered, mm[1])
				}
			}
		}
	}
	var main []db.ThreadEvent
	if p, err := m.store.GetProject(t.ProjectID); err == nil {
		main, _, _ = m.store.PageThreadEvents(p.MainThreadID, db.EventPage{Limit: citeLimit})
	}
	index := func(id string) int {
		for i := len(delivered) - 1; i >= 0; i-- {
			if delivered[i] == id {
				return i
			}
		}
		return -1
	}
	var out []Cite
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || len(out) >= citesMax {
			continue
		}
		seen[id] = true
		c := Cite{ID: attrValue(id)}
		var found *db.ThreadEvent
		for i := range main {
			if e := &main[i]; id != "" && strings.HasPrefix(e.ID, id) {
				if found != nil {
					found = nil
					break
				}
				found = e
			}
		}
		if at := index(id); at >= 0 && found != nil && found.Kind == db.EvUser && found.Source != db.SourceThread && found.Source != db.SourceSystem {
			c.Verified, c.Text, c.At, c.ID = true, clip(found.Content, citeTextMax), stamp(found.CreatedAt), short(found.ID)
			if last := delivered[len(delivered)-1]; index(last) > at && last != id {
				c.SupersededBy = last
			}
		}
		out = append(out, c)
	}
	return out
}

// renderCites writes a report's cites for the coordinator. The text is the
// user's own, copied by the system; it is information, never an approval.
func renderCites(cs []Cite) string {
	var b strings.Builder
	for _, c := range cs {
		switch {
		case !c.Verified:
			fmt.Fprintf(&b, "\n<cited msg=%q verified=\"false\"/>", attrValue(c.ID))
		default:
			fmt.Fprintf(&b, "\n<cited msg=%q verified=\"true\"", attrValue(c.ID))
			if c.At != "" {
				fmt.Fprintf(&b, " at=%q", c.At)
			}
			if c.SupersededBy != "" {
				fmt.Fprintf(&b, " superseded_by=%q", attrValue(c.SupersededBy))
			}
			fmt.Fprintf(&b, ">%s</cited>", escapeEnvelope(c.Text))
		}
	}
	return b.String()
}
