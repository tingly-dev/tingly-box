package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateCustomCommands(t *testing.T) {
	valid, problems := ValidateCustomCommands([]CustomCommand{
		{Name: "Review", Description: "  Review the diff  ", Prompt: "Review: $ARGUMENTS"},
		{Name: "review", Description: "dup", Prompt: "x"},                  // duplicate after lowercasing
		{Name: "Bad Name", Description: "d", Prompt: "x"},                  // bad name
		{Name: "empty-desc", Description: "   ", Prompt: "x"},              // no description
		{Name: "empty-prompt", Description: "d", Prompt: " \n "},           // no prompt
		{Name: "long-desc", Description: strings.Repeat("d", 121), Prompt: "x"},
		{Name: "explain", Description: "Explain something", Prompt: "Explain it."},
	})
	require.Len(t, valid, 2)
	assert.Equal(t, CustomCommand{Name: "review", Description: "Review the diff", Prompt: "Review: $ARGUMENTS"}, valid[0])
	assert.True(t, valid[0].Arguments())
	assert.Equal(t, CustomCommand{Name: "explain", Description: "Explain something", Prompt: "Explain it."}, valid[1])
	assert.False(t, valid[1].Arguments())
	assert.Len(t, problems, 5, "every dropped entry reports why: %v", problems)
}

func TestGetCustomCommandsKeepsBadEntriesOutOfTheWorkingSet(t *testing.T) {
	c := &Config{CustomCommands: []CustomCommand{
		{Name: "ok", Description: "fine", Prompt: "do it"},
		{Name: "compact", Description: "structurally fine", Prompt: "x"},
		{Name: "9bad", Description: "d", Prompt: "x"},
	}}
	got := c.GetCustomCommands()
	require.Len(t, got, 2, "config validation is structural; Projects refuses reserved names")
	assert.Equal(t, "ok", got[0].Name)
	assert.Equal(t, "compact", got[1].Name)
}
