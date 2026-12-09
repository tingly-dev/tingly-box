package engine

import (
	"sync"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// newTranscript returns the transcript of one agent process: the agent's
// own (agentboot.Transcriber) when it has one. The engine itself knows no
// agent's messages, so an agent without one gets only what the engine can
// read itself, the neutral compaction events.
func (e *Engine) newTranscript() agentboot.Transcript {
	if e.agent != nil {
		t, err := e.agent.NewTranscript("")
		if err == nil {
			return t
		}
		noTranscriptOnce.Do(func() {
			logrus.WithError(err).Warn("agentboot/engine: the agent's messages will not be recorded")
		})
	}
	return neutralTranscript{}
}

var noTranscriptOnce sync.Once

// neutralTranscript records the events agentboot itself defines and nothing
// of any agent's own messages.
type neutralTranscript struct{}

func (neutralTranscript) Entries(raw any, _ bool) []transcript.Entry {
	if ev, ok := raw.(agentboot.CompactEvent); ok {
		return []transcript.Entry{agentboot.CompactEntry(ev)}
	}
	return nil
}

func (neutralTranscript) InitMode(any) (string, bool) { return "", false }
