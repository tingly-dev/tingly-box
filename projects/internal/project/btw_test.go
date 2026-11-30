package project

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// /btw typed as a message is refused and never reaches the agent or the
// transcript: it belongs to the btw box, which answers beside the thread.
func TestBtwIsNotAMessage(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	before, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	sentBefore := len(ca.sent())

	_, err = svc.SendWith(context.Background(), th.ID, "/btw why is the sky blue?", nil, Source{}, SendInsert)
	require.ErrorIs(t, err, ErrBtwNotMessage)

	after, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	assert.Len(t, after, len(before), "a /btw message must not add an event")
	assert.Len(t, ca.sent(), sentBefore, "a /btw message must not reach the agent")
}

// A side question is validated before any session work: an empty question is
// a prompt, an over-long one is refused.
func TestSideQuestionValidation(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	before, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	sentBefore := len(ca.sent())

	_, err = svc.SideQuestion(context.Background(), th.ID, "   ", Source{})
	require.ErrorIs(t, err, ErrBtwEmpty)

	_, err = svc.SideQuestion(context.Background(), th.ID, strings.Repeat("a", MaxBtwQuestion+1), Source{})
	require.ErrorIs(t, err, ErrBtwTooLong)

	after, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	assert.Len(t, after, len(before), "validation writes nothing")
	assert.Len(t, ca.sent(), sentBefore)
}

// ParseBtw reads the command the btw box and a pasted message share.
func TestParseBtw(t *testing.T) {
	for text, want := range map[string]string{
		"/btw why?":     "why?",
		"/BTW  spaced ": "spaced",
		"/btw":          "",
	} {
		got, ok := ParseBtw(text)
		assert.True(t, ok, "%q", text)
		assert.Equal(t, want, got, "%q", text)
	}
	if _, ok := ParseBtw("please /btw this"); ok {
		t.Error("only a whole-message command is /btw")
	}
}

// This fixture's engine has no resident pool, so a stopped session cannot be
// resumed and the host says to send a message first. (Production engines have
// a pool and reopen the session instead; see agentboot's
// TestEngine_SideQuestion_ResurrectsStoppedSession.)
func TestSideQuestionWithoutAResidentPool(t *testing.T) {
	ca := &commandAgent{}
	_, svc, _, th := commandFixture(t, ca)

	_, err := svc.SideQuestion(context.Background(), th.ID, "what is the plan?", Source{})
	require.ErrorIs(t, err, ErrBtwNoSession)
}
