package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tingly-dev/tingly-box/remote/agent"
)

// The /project list marks a project the user starred in the Web with a star
// after its name, and keeps the chat's current project's ✓. A star never moves
// a project: the numbers stay in the list's own (creation) order.
func TestProjectListMarksStarredProjects(t *testing.T) {
	choices := []agent.ProjectChoice{
		{ID: "p1", Name: "Tingly Box"},
		{ID: "p2", Name: "Notes App", Starred: true},
		{ID: "p3", Name: "Blog", Starred: true},
	}

	got := projectListText(choices, "p2")

	assert.Contains(t, got, "1. Tingly Box\n", "an unstarred project keeps its plain row")
	assert.Contains(t, got, "2. Notes App ⭐ ✓", "a starred current project carries the star and the check")
	assert.Contains(t, got, "3. Blog ⭐", "a starred project carries the star")
	assert.NotContains(t, got, "Tingly Box ⭐", "the star is the starred projects', not every row's")
	assert.Equal(t, []string{"p1", "p2", "p3"}, choiceIDs(choices), "a star does not reorder the list")
}

// A starred project's star goes after the name, before the check: the star
// says what the project is, the check says where the chat is.
func TestProjectListStarPrecedesTheCurrentMark(t *testing.T) {
	got := projectListText([]agent.ProjectChoice{{ID: "p1", Name: "Solo", Starred: true}}, "p1")
	assert.Contains(t, got, "1. Solo ⭐ ✓")
	assert.NotContains(t, got, "1. Solo ✓ ⭐")
}

func choiceIDs(choices []agent.ProjectChoice) []string {
	out := make([]string, len(choices))
	for i, c := range choices {
		out[i] = c.ID
	}
	return out
}
