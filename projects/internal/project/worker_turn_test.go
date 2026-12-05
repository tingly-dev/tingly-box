package project

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
)

// Every role reads a turn's end through outcomeOf; this is the whole table.
func TestOutcomeOf(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name     string
		end      engine.TurnEnd
		userStop bool
		want     outcome
	}{
		{"completed", engine.TurnEnd{}, false, outcomeDone},
		{"failed", engine.TurnEnd{Err: boom}, false, outcomeFailed},
		{"stopped by the user", engine.TurnEnd{Stopped: true}, true, outcomeStopped},
		{"the user's stop wins over an error that raced it", engine.TurnEnd{Err: boom}, true, outcomeStopped},
		{"stopped by pause, restart or shutdown", engine.TurnEnd{Stopped: true}, false, outcomeInterrupted},
		{"cancelled before launch", engine.TurnEnd{Stopped: true, NotStarted: true}, false, outcomeInterrupted},
		{"Claude ran its own turn first", engine.TurnEnd{NotSent: true}, false, outcomeNotSent},
		{"not sent and stopped meanwhile", engine.TurnEnd{NotSent: true}, true, outcomeWithdrawn},
	}
	for _, c := range cases {
		got := outcomeOf(c.end, c.userStop)
		assert.Equal(t, c.want, got, "%s: got %s", c.name, got)
	}
	assert.False(t, outcomeNotSent.reached())
	assert.False(t, outcomeWithdrawn.reached())
	assert.True(t, outcomeInterrupted.reached())
}
