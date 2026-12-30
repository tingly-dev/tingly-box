package project

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The coordinator reads a thread's links with their repository as soon as
// they are in more than one, so "#13" never stands for the wrong one.
func TestLinksNoteNamesTheRepositoryWhenThereAreSeveral(t *testing.T) {
	one := []db.ThreadLink{{Kind: db.LinkPR, Repo: "acme/app", Number: 5, State: db.LinkStateOpen}}
	assert.Equal(t, " prs=#5(open)", linksNote(one))
	two := append(one, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/ssh", Number: 13, State: db.LinkStateOpen})
	assert.Equal(t, " prs=acme/app#5(open),acme/ssh#13(open)", linksNote(two))
}
