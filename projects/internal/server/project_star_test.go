package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A star is the project's, stored on the backend: PATCH sets and clears it,
// the project and the project list read it back, and another project keeps
// its own. This is what the IM /project list reads.
func TestAProjectStarIsStoredAndReadBack(t *testing.T) {
	_, c := newServer(t, quietAgents())
	var starred, plain db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "Starred"}, &starred))
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "Plain"}, &plain))

	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+starred.ID, map[string]any{"starred": true}, nil))
	var detail struct {
		Project db.Project `json:"project"`
	}
	require.Equal(t, http.StatusOK, c.do("GET", "/projects/"+starred.ID, nil, &detail))
	assert.True(t, detail.Project.Starred, "setting the star is stored")

	var list struct {
		Projects []struct {
			ID      string `json:"id"`
			Starred bool   `json:"starred"`
		} `json:"projects"`
	}
	require.Equal(t, http.StatusOK, c.do("GET", "/projects", nil, &list))
	stars := map[string]bool{}
	for _, p := range list.Projects {
		stars[p.ID] = p.Starred
	}
	assert.True(t, stars[starred.ID], "the list carries the stored star")
	assert.False(t, stars[plain.ID], "an unstarred project stays unstarred")

	var got db.Project
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+starred.ID, map[string]any{"starred": false}, &got))
	assert.False(t, got.Starred)
	require.Equal(t, http.StatusOK, c.do("GET", "/projects/"+starred.ID, nil, &detail))
	assert.False(t, detail.Project.Starred, "clearing the star is stored too")
}
