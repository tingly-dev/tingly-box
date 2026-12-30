package gitcli

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/gittest"
)

// The status probes run while an agent or the user may be committing in the
// same work tree. A `git status` that refreshes the index takes index.lock,
// and a commit that starts meanwhile fails with "index.lock: File exists", so
// the probes must leave the index alone.
func TestStatusProbesDoNotRewriteTheIndex(t *testing.T) {
	repo := gittest.NewRepo(t)
	// Same content, new mtime: the index's stat data is stale, so a plain
	// `git status` would refresh it and write the index back.
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(repo, "README.md"), later, later))
	index := filepath.Join(repo, ".git", "index")
	before, err := os.ReadFile(index)
	require.NoError(t, err)

	assert.False(t, Stats(context.Background(), repo, "main").Uncommitted)
	info, err := InspectRepo(context.Background(), repo)
	require.NoError(t, err)
	assert.False(t, info.Dirty)

	after, err := os.ReadFile(index)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the probes wrote the index")
}
