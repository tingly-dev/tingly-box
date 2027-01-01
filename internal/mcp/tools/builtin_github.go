package tools

const (
	// BuiltinGitHubSourceID is the built-in GitHub source: mcphub's gh-backed
	// toolset, run by the hidden `mcp-github` subcommand, with no token to
	// configure (the host's own `gh auth login` signs in).
	BuiltinGitHubSourceID   = "github-builtin"
	BuiltinGitHubSourceName = "GitHub (gh)"
)
