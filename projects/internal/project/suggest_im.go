package project

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Threads the coordinator proposes (a suggestions card) are offered to the
// project's chats like a decision: a button for each, one for all, or the reply
// "start 1,3" / "start all". One answer settles the card in the chats; whatever
// is left can be started on the web.

const (
	// choiceStartAll is the value of the button that starts every proposal.
	choiceStartAll = "sall"
	// choiceDismissAll is the value of the button that declines every proposal.
	choiceDismissAll = "dall"
	// maxSuggestionButtons is how many proposals get a button of their own.
	maxSuggestionButtons = 6
	// choiceReopen is the value of the button that reopens a card's source thread.
	choiceReopen = "ropen"
)

// choiceStart is the value of the button that starts proposal i.
func choiceStart(i int) string { return "s" + strconv.Itoa(i) }

// startOfChoice reads a button value made by choiceStart or choiceStartAll: the
// proposals to start, nil for all of them.
func startOfChoice(value string) (indexes []int, ok bool) {
	if value == choiceStartAll {
		return nil, true
	}
	n, err := strconv.Atoi(strings.TrimPrefix(value, "s"))
	return []int{n}, err == nil && strings.HasPrefix(value, "s") && n >= 0
}

// dismissOfChoice reads the button value that declines every proposal.
func dismissOfChoice(value string) (indexes []int, ok bool) {
	return nil, value == choiceDismissAll
}

// dismissOfReply reads a reply such as "dismiss 1,3" or "dismiss all" as the
// proposals to decline (nil for all). It is startOfReply under the other verb.
func dismissOfReply(n int, text string) (indexes []int, ok bool) {
	return replyIndexes(n, text, "dismiss")
}

// startOfReply reads a reply such as "start 1,3" or "start all" as proposals
// to start (nil for all). ok is false for anything else, and for numbers that
// are not among the n proposals.
func startOfReply(n int, text string) (indexes []int, ok bool) {
	return replyIndexes(n, text, "start")
}

// replyIndexes reads "<verb> 1,3" or "<verb> all" as proposal indexes (nil
// for all), refusing numbers outside 1..n.
func replyIndexes(n int, text, verb string) (indexes []int, ok bool) {
	rest, found := strings.CutPrefix(strings.ToLower(strings.TrimSpace(text)), verb)
	if !found || (rest != "" && !strings.ContainsAny(rest[:1], " \t:,.")) {
		return nil, false
	}
	rest = strings.Trim(rest, " \t:,.!")
	if rest == "all" || rest == "everything" {
		return nil, true
	}
	fields := strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == ' ' || r == '，' || r == '、' || r == '#' })
	if len(fields) == 0 {
		return nil, false
	}
	seen := map[int]bool{}
	for _, f := range fields {
		k, err := strconv.Atoi(f)
		if err != nil || k < 1 || k > n {
			return nil, false
		}
		if !seen[k-1] {
			seen[k-1] = true
			indexes = append(indexes, k-1)
		}
	}
	return indexes, true
}

// pendingSuggestions returns a suggestions card of a main thread that still
// has proposals not started.
func (c *Coordinator) pendingSuggestions(threadID, eventID string) (db.ThreadEvent, []Suggestion, bool) {
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil || m.ThreadID != threadID || m.Kind != db.EvSuggestions {
		return db.ThreadEvent{}, nil, false
	}
	var pl suggestionsPayload
	if json.Unmarshal([]byte(m.Payload), &pl) != nil {
		return db.ThreadEvent{}, nil, false
	}
	for _, s := range pl.Suggestions {
		if s.ThreadID == "" && !s.Dismissed && !s.Superseded {
			return *m, pl.Suggestions, true
		}
	}
	return db.ThreadEvent{}, nil, false
}

// reopenOfChoice reports the value of the button that reopens the card's
// source thread; reopenOfReply reads a reply "reopen" as that choice.
func reopenOfChoice(value string) bool { return value == choiceReopen }

func reopenOfReply(text string) bool {
	return strings.EqualFold(strings.TrimSpace(strings.Trim(text, " \t:,.!")), "reopen")
}

// suggestions offers the proposed threads of a suggestions card to the chats
// of the project, and a card's offer to reopen its source thread.
func (r *Relay) suggestions(e db.ThreadEvent) {
	var pl suggestionsPayload
	if json.Unmarshal([]byte(e.Payload), &pl) != nil || len(pl.Suggestions) == 0 {
		return
	}
	reopen := pl.Reopen != nil && !pl.Reopen.Done && !pl.Reopen.Dismissed
	t, err := r.store.GetThread(e.ThreadID)
	if err != nil {
		return
	}
	var lines []string
	var choices []agent.Choice
	if reopen {
		choices = append(choices, agent.Choice{Value: choiceReopen, Label: msgcat.Text(msgcat.KeyRelayReopenOption, threadTag(pl.Reopen.Seq, pl.Reopen.Title))})
	} else {
		choices = append(choices, agent.Choice{Value: choiceStartAll, Label: msgcat.Text(msgcat.KeyRelayStartAll)})
	}
	for i, s := range pl.Suggestions {
		if s.ThreadID != "" || s.Dismissed || s.Superseded {
			continue
		}
		line := msgcat.Text(msgcat.KeyRelaySuggestionsLine, i+1, s.Title)
		if task := oneLine(s.Task); task != "" && task != s.Title {
			line += ": " + task
		}
		lines = append(lines, line)
		if len(pl.Suggestions) <= maxSuggestionButtons {
			choices = append(choices, agent.Choice{Value: choiceStart(i), Label: msgcat.Text(msgcat.KeyRelayStartOption, i+1, s.Title)})
		}
	}
	if len(lines) == 0 {
		return
	}
	if !reopen {
		choices = append(choices, agent.Choice{Value: choiceDismissAll, Label: msgcat.Text(msgcat.KeyRelayDismissAll)})
	}
	body := msgcat.Text(msgcat.KeyRelaySuggestionsBody, strings.Join(lines, "\n"))
	if reopen {
		body = msgcat.Text(msgcat.KeyRelayReopenBody, threadTag(pl.Reopen.Seq, pl.Reopen.Title)) + "\n" + strings.Join(lines, "\n")
	}
	r.enqueueJob(relayJob{
		threadIDs:        []string{e.ThreadID},
		requestProjectID: t.ProjectID,
		text:             body + "\n" + msgcat.Text(msgcat.KeyRelaySuggestionsHint),
		quote:            msgcat.Text(msgcat.KeyRelaySuggestionsQuote),
		request:          &pendingRequest{threadID: e.ThreadID, requestID: e.ID},
		prompt:           &agent.Prompt{ThreadID: e.ThreadID, RequestID: e.ID, Text: body, Choices: choices},
	})
}

// CardSettled restates a proposal card in the chats it was shown to, with
// what happened to each proposal (started, dismissed, expired) and where, so
// none offers buttons for it any more, and stops taking their next message as
// its answer. The web card gets the same change through publishEvent.
func (r *Relay) CardSettled(e db.ThreadEvent, src Source) {
	if r == nil || r.sink == nil {
		return
	}
	var pl suggestionsPayload
	if json.Unmarshal([]byte(e.Payload), &pl) != nil {
		return
	}
	var started, dismissed, expired, left []string
	reopened := ""
	if pl.Reopen != nil && pl.Reopen.Done {
		reopened = threadTag(pl.Reopen.Seq, pl.Reopen.Title)
	}
	for _, s := range pl.Suggestions {
		switch {
		case s.ThreadID != "":
			name := s.Title
			if t, err := r.store.GetThread(s.ThreadID); err == nil {
				name = threadTag(t.Seq, t.Title)
			}
			started = append(started, name)
		case s.Dismissed:
			dismissed = append(dismissed, s.Title)
		case s.Superseded:
			expired = append(expired, s.Title)
		default:
			left = append(left, s.Title)
		}
	}
	where := msgcat.Text(msgcat.KeyRelayWhereWeb)
	switch src.Kind {
	case db.SourceIM:
		where = msgcat.Text(msgcat.KeyRelayWhereChat)
	case db.SourceSystem:
		where = msgcat.Text(msgcat.KeyRelayWhereAuto)
	}
	var lines []string
	if reopened != "" {
		lines = append(lines, msgcat.Text(msgcat.KeyRelayCardReopened, where, reopened))
	}
	if len(started) > 0 {
		lines = append(lines, msgcat.Text(msgcat.KeyRelayCardStarted, where, strings.Join(started, ", ")))
	}
	if len(dismissed) > 0 {
		lines = append(lines, msgcat.Text(msgcat.KeyRelayCardDismissed, where, strings.Join(dismissed, ", ")))
	}
	if len(expired) > 0 {
		lines = append(lines, msgcat.Text(msgcat.KeyRelayCardExpired, where, strings.Join(expired, ", ")))
	}
	if len(left) > 0 {
		// The buttons are gone from the chat copy; the web card still
		// offers what is left.
		lines = append(lines, msgcat.Text(msgcat.KeyRelayCardStillProposed, strings.Join(left, ", ")))
	}
	if len(lines) == 0 {
		return
	}
	r.forget(e.ID)
	r.enqueueJob(relayJob{settle: e.ID, text: strings.Join(lines, "\n")})
}
