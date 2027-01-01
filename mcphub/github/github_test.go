package github

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/mcphub/gh"
	"github.com/tingly-dev/tingly-box/mcphub/tool"
)

// fakeGH is a gh that appends "<args>\n<stdin>" to a log and answers by the
// request line: the first matching "pattern<TAB>json" of answers, else {}.
func fakeGH(t *testing.T, answers ...string) (bin string, requests func() string) {
	t.Helper()
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "gh"), filepath.Join(dir, "log")
	var cases strings.Builder
	for _, a := range answers {
		pat, out, _ := strings.Cut(a, "\t")
		cases.WriteString("  *\"" + pat + "\"*) printf '%s' '" + out + "' ;;\n")
	}
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\ncat >> " + log + "\necho >> " + log + "\ncase \"$*\" in\n" + cases.String() + "  *) printf '%s' '{}' ;;\nesac\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
	return bin, func() string { b, _ := os.ReadFile(log); return string(b) }
}

func call(t *testing.T, bin, name string, args map[string]any) (string, bool) {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	require.NoError(t, register(srv, Client{Runner: gh.Runner{Bin: bin}}))
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(context.Background(), st, nil)
	require.NoError(t, err)
	defer func() { _ = ss.Close() }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	require.NoError(t, err)
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestToolNamesAreTheOfficialSubset(t *testing.T) {
	names := map[string]bool{}
	for _, d := range Tools(Client{}) {
		names[d.Name] = true
	}
	for _, want := range []string{"get_me", "list_issues", "issue_read", "issue_write", "add_issue_comment",
		"list_pull_requests", "pull_request_read", "create_pull_request", "update_pull_request", "list_branches", "get_file_contents"} {
		assert.True(t, names[want], want)
	}
	assert.Len(t, names, 11)
}

func TestCreatePullRequestWithoutBaseUsesTheDefaultBranch(t *testing.T) {
	bin, requests := fakeGH(t, "repos/o/r\t{\"default_branch\":\"trunk\"}")
	_, isErr := call(t, bin, "create_pull_request", map[string]any{"owner": "o", "repo": "r", "title": "T", "head": "feat"})
	require.False(t, isErr)
	log := requests()
	assert.Contains(t, log, "api -X GET repos/o/r\n")
	assert.Contains(t, log, "api -X POST --input - repos/o/r/pulls")
	assert.Contains(t, log, `"base":"trunk"`)
	assert.Contains(t, log, `"head":"feat"`)
}

func TestCreatePullRequestKeepsAGivenBase(t *testing.T) {
	bin, requests := fakeGH(t)
	_, isErr := call(t, bin, "create_pull_request", map[string]any{"owner": "o", "repo": "r", "title": "T", "head": "feat", "base": "dev"})
	require.False(t, isErr)
	assert.NotContains(t, requests(), "api -X GET repos/o/r\n", "no lookup when base is given")
	assert.Contains(t, requests(), `"base":"dev"`)
}

func TestGetFileContentsEscapesThePathSegmentBySegment(t *testing.T) {
	bin, requests := fakeGH(t)
	_, isErr := call(t, bin, "get_file_contents", map[string]any{"owner": "o", "repo": "r", "path": "docs/a b/c#d.md", "ref": "feat/x y"})
	require.False(t, isErr)
	assert.Contains(t, requests(), "repos/o/r/contents/docs/a%20b/c%23d.md?ref=feat%2Fx+y")

	for _, bad := range []string{"../../../user", "a/../b"} {
		bin, requests := fakeGH(t)
		out, isErr := call(t, bin, "get_file_contents", map[string]any{"owner": "o", "repo": "r", "path": bad})
		assert.True(t, isErr, bad)
		assert.Contains(t, out, "segment")
		assert.Empty(t, requests(), "a climbing path never reaches gh")
	}
}

func TestOwnerAndRepoMustBeGitHubNames(t *testing.T) {
	for _, in := range []map[string]any{
		{"owner": "o/../x", "repo": "r"},
		{"owner": "o", "repo": "r?x=1"},
		{"owner": "", "repo": "r"},
	} {
		bin, requests := fakeGH(t)
		out, isErr := call(t, bin, "list_branches", in)
		assert.True(t, isErr, "%v", in)
		assert.Contains(t, out, "invalid", "%v", in)
		assert.Empty(t, requests())
	}
}

func TestIssueWriteCreatesOrUpdates(t *testing.T) {
	bin, requests := fakeGH(t)
	_, isErr := call(t, bin, "issue_write", map[string]any{"owner": "o", "repo": "r", "title": "T", "body": "B"})
	require.False(t, isErr)
	assert.Contains(t, requests(), "api -X POST --input - repos/o/r/issues")

	bin, requests = fakeGH(t)
	_, isErr = call(t, bin, "issue_write", map[string]any{"owner": "o", "repo": "r", "issue_number": 7, "state": "closed"})
	require.False(t, isErr)
	assert.Contains(t, requests(), "api -X PATCH --input - repos/o/r/issues/7")
	assert.Contains(t, requests(), `"state":"closed"`)
	assert.NotContains(t, requests(), `"title"`, "only the fields that are set change")

	_, isErr = call(t, bin, "issue_write", map[string]any{"owner": "o", "repo": "r"})
	assert.True(t, isErr, "a title is required to create")
}

func TestFailuresAreRedacted(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\necho 'bad ghp_abcdefghijklmnopqrstuvwxyz0123' >&2\nexit 1\n"), 0o755))
	out, isErr := call(t, bin, "get_me", map[string]any{})
	assert.True(t, isErr)
	assert.NotContains(t, out, "ghp_abcdef")
}

var _ = tool.StrProp
