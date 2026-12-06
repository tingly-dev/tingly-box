package project

import "github.com/tingly-dev/tingly-box/agentboot/engine"

// outcome is how a Worker's turn ended, read the same way for every role
// (.design/worker-loop.md §4.2). Each role still decides what to do with it:
// see the reactions table there.
type outcome int

const (
	// outcomeDone: the turn ran to its end.
	outcomeDone outcome = iota
	// outcomeStopped: the user stopped a turn that reached Claude; what it
	// produced so far stays.
	outcomeStopped
	// outcomeInterrupted: something other than the user ended a turn that
	// reached Claude (pause, archive, restart, shutdown, the turn's own
	// deadline); its effects are not known.
	outcomeInterrupted
	// outcomeNotSent: nothing reached Claude, because it was running a turn
	// of its own; the message waits for that turn and goes again.
	outcomeNotSent
	// outcomeWithdrawn: nothing reached Claude and the user stopped the
	// message meanwhile; it is dropped, not sent again.
	outcomeWithdrawn
	// outcomeFailed: the turn ended with an error.
	outcomeFailed
)

func (o outcome) String() string {
	return [...]string{"done", "stopped", "interrupted", "not sent", "withdrawn", "failed"}[o]
}

// outcomeOf reads a turn's end. userStop is whether the user stopped this
// turn's message (the stop button, an interrupt for another message): the
// engine reports any stop alike, so the role says which ones were the user's.
// Start returning false is read as TurnEnd{NotSent: true}.
func outcomeOf(end engine.TurnEnd, userStop bool) outcome {
	switch {
	case end.NotSent && userStop:
		return outcomeWithdrawn
	case end.NotSent:
		return outcomeNotSent
	case userStop:
		return outcomeStopped
	case end.Err != nil:
		return outcomeFailed
	case end.Stopped:
		return outcomeInterrupted
	default:
		return outcomeDone
	}
}

// reached reports whether the turn's message reached Claude, so the turn
// counts and its output is the conversation's.
func (o outcome) reached() bool { return o != outcomeNotSent && o != outcomeWithdrawn }
