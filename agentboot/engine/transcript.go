package engine

import (
	"context"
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

// Support reports what the engine's agent offers beyond the core (its
// optional controls and events); empty when it cannot say.
func (e *Engine) Support(ctx context.Context) agentboot.Support {
	if e.agent == nil {
		return agentboot.Support{}
	}
	s, err := e.agent.Support(ctx, "")
	if err != nil {
		return agentboot.Support{}
	}
	return s
}

// RenderSessionConfig renders c as the config file the engine's agent reads
// (agentboot.ConfigRenderer); the host writes it and names it in the launch.
func (e *Engine) RenderSessionConfig(c agentboot.SessionConfig) ([]byte, error) {
	if e.agent == nil {
		return nil, agentboot.ErrConfigUnsupported
	}
	return e.agent.RenderSessionConfig("", c)
}
