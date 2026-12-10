package agentboot

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// Transcriber is implemented by an [Agent] that can turn its own messages
// (the values it emits as [MessageEvent].Raw) into agent-neutral transcript
// entries. Optional: a host such as the engine asks for it through
// [AgentService.NewTranscript], and an agent without it gives
// [ErrTranscriptUnsupported].
type Transcriber interface {
	NewTranscript() Transcript
}

// Transcript turns one agent process's messages into transcript entries. It
// keeps state across that process's turns (dedupe, the turn's usage tally),
// so a host makes one per process and calls it from the reader of that
// process's events, never concurrently.
type Transcript interface {
	// Entries converts one MessageEvent.Raw value. hostCompaction says the
	// turn is a compaction the host asked for, whose agent-written text
	// belongs to the compact entry, not to the conversation.
	Entries(raw any, hostCompaction bool) []transcript.Entry
	// InitMode reports the permission mode the agent says a session runs in,
	// when raw is the agent's announcement of the session (ok false
	// otherwise). An agent may run a requested mode it cannot have as another
	// one without an error; this is the only sign.
	InitMode(raw any) (mode string, ok bool)
}

// ErrTranscriptUnsupported is returned by [AgentService.NewTranscript] for an
// agent that does not implement [Transcriber].
var ErrTranscriptUnsupported = errors.New("agentboot: agent cannot produce transcript entries")

// NewTranscript returns a transcript for one process of the agent of
// agentType (the default when empty); ErrTranscriptUnsupported if that agent
// cannot make one.
func (s *AgentService) NewTranscript(agentType AgentType) (Transcript, error) {
	agent, err := s.resolveAgent(agentType)
	if err != nil {
		return nil, err
	}
	t, ok := agent.(Transcriber)
	if !ok {
		return nil, ErrTranscriptUnsupported
	}
	return t.NewTranscript(), nil
}

// CompactEntry renders a CompactEvent as a transcript entry. Content is a
// one-line text for hosts that only print it; Payload is the event.
func CompactEntry(ev CompactEvent) transcript.Entry {
	payload, _ := json.Marshal(ev)
	var text string
	switch ev.Phase {
	case CompactStarted:
		text = "compacting the conversation"
	case CompactFailed:
		text = "could not compact"
		if ev.Reason != "" {
			text += ": " + ev.Reason
		}
	default:
		text = "compacted the conversation"
		if ev.Result.Reported.Tokens {
			text = fmt.Sprintf("compacted the conversation: %d → %d tokens", ev.Result.TokensBefore, ev.Result.TokensAfter)
		}
	}
	return transcript.Entry{Kind: transcript.KindCompact, Content: text, Payload: payload, Timestamp: time.Now()}
}
