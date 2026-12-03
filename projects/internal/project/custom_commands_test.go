package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
)

type commandHost struct {
	testHost
	cmds []CustomCommand
}

func (h commandHost) CustomCommands(context.Context) ([]CustomCommand, error) { return h.cmds, nil }

func TestParseCommandRecognisesCustomNames(t *testing.T) {
	customs := map[string]bool{"review": true, "explain": true}
	for text, want := range map[string]command{
		"/review":                 {kind: cmdCustom, name: "review"},
		"/review the diff":        {kind: cmdCustom, name: "review", args: "the diff"},
		"/Review":                 {kind: cmdCustom, name: "review"},
		"  /explain  x  ":         {kind: cmdCustom, name: "explain", args: "x"},
		"/reviewfoo":              {},
		"please /review the diff": {},
		"/compact":                {kind: cmdCompact, name: "compact"},
	} {
		assert.Equal(t, want, parseCommandWith(text, customs), "%q", text)
	}
	// Without the registry the same text is ordinary.
	assert.Equal(t, command{}, parseCommand("/review the diff"))
}

func TestValidateCustomCommandsDropsReservedAndBadEntries(t *testing.T) {
	got := ValidateCustomCommands([]CustomCommand{
		{Name: "review", Description: "Review", Prompt: "Review $ARGUMENTS"},
		{Name: "compact", Description: "shadow", Prompt: "x"},      // built-in
		{Name: "model", Description: "shadow", Prompt: "x"},        // Claude Code name
		{Name: "REVIEW", Description: "dup", Prompt: "x"},          // duplicate (case-insensitive)
		{Name: "no-desc", Prompt: "x"},                             // no description
		{Name: "no-prompt", Description: "d", Prompt: "  "},        // no prompt
		{Name: "Bad Name", Description: "d", Prompt: "x"},          // bad name
		{Name: "explain", Description: "Explain", Prompt: "do it"}, // no placeholder
	})
	require.Len(t, got, 2)
	assert.Equal(t, "review", got[0].Name)
	assert.True(t, got[0].Arguments, "a $ARGUMENTS prompt takes arguments")
	assert.Equal(t, "explain", got[1].Name)
	assert.False(t, got[1].Arguments)
}

func TestExpandCustomCommand(t *testing.T) {
	withArgs := CustomCommand{Prompt: "Review: $ARGUMENTS\n", Arguments: true}
	assert.Equal(t, "Review: the diff", expandCustomCommand(withArgs, "  the diff "))
	assert.Equal(t, "Review:", expandCustomCommand(withArgs, ""), "an empty argument leaves the placeholder empty")

	noArgs := CustomCommand{Prompt: "Review the working tree."}
	assert.Equal(t, "Review the working tree.", expandCustomCommand(noArgs, ""))
	assert.Equal(t, "Review the working tree.\n\nextra context", expandCustomCommand(noArgs, "extra context"))
}

func TestServiceSendsExpandedCustomCommandAndListsIt(t *testing.T) {
	ca := &commandAgent{}
	cmds := []CustomCommand{
		{Name: "review", Description: "Review the diff", Prompt: "Review this: $ARGUMENTS"},
		{Name: "plain", Description: "Small talk", Prompt: "Say hello."},
	}
	f, svc := newServiceFixture(t, commandHost{cmds: cmds}, ca.script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})

	info := svc.CustomCommands()
	require.Len(t, info, 2)
	assert.Equal(t, CustomCommandInfo{Name: "review", Description: "Review the diff", Arguments: true, Prompt: "Review this: $ARGUMENTS"}, info[0])
	assert.Equal(t, CustomCommandInfo{Name: "plain", Description: "Small talk", Prompt: "Say hello."}, info[1])

	_, err := svc.Send(context.Background(), th.ID, "/review the diff", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		sent := ca.sent()
		return len(sent) > 0 && sent[len(sent)-1] == "Review this: the diff"
	}, 5*time.Second, 5*time.Millisecond, "the prompt is sent with the arguments folded in")

	_, err = svc.Send(context.Background(), th.ID, "/plain", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		sent := ca.sent()
		return len(sent) > 0 && sent[len(sent)-1] == "Say hello."
	}, 5*time.Second, 5*time.Millisecond)
}
