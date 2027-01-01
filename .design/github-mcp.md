# GitHub MCP: a fixed subset of the official server

Tracking issue: TEP #2308. Builds on `mcp.md`.

## Decision

GitHub support is the official `github/github-mcp-server`'s tool set, offered
two ways that wear the same **preset** and so the same two limits:

1. **Remote** (the original path): the hosted server
   `https://api.githubcopilot.com/mcp/` as an ordinary MCP source with a PAT as
   Bearer. It serves the whole subset below.
2. **Built-in, over the host's `gh`** (`github-builtin`, "GitHub (gh)"): the
   hidden `tingly-box mcp-github` subcommand serves the common part of the
   subset from `mcphub/github`, signed in as the user by `gh auth login`. No
   token to create, store or rotate. It is a normal stdio source with
   `preset: "github"`, **off until the user turns it on**, like the web tools.

We do not write GitHub tools beyond that. What Tingly Box adds is the preset and
two limits, because the upstream server exposes 80+ tools, about half of them
writes, including destructive and account-wide ones.

### Why both, and not only the built-in one

The built-in toolset has 11 tools (`get_me`, `list_issues`, `issue_read`,
`issue_write`, `add_issue_comment`, `list_pull_requests`, `pull_request_read`,
`create_pull_request`, `update_pull_request`, `list_branches`,
`get_file_contents`), all inside the subset and under the same scope check. The
subset also has commits, releases, tags, trees, review comments and Actions
reads, which only the hosted server serves; and a machine without `gh` (a
server host, a container) cannot use the built-in one. So the remote PAT path
is **kept, not removed**: removing it would drop those tools and break existing
`preset: github` sources with no migration that could replace them. An earlier
attempt (#2657) removed it; that is not done here. The built-in source is the
zero-config way for a desktop user; the PAT is the way for everyone else.

GitHub Enterprise: the built-in source reads `GH_HOST` / `GH_TOKEN` from its
`env` (kept across restarts), which `gh` honours.

## The subset is fixed

A source with `preset: "github"` only ever offers the tools in
`internal/mcp/tools/github.go` (`githubSubset`): `get_me`; repository reads
(files, branches, commits, tree, releases, tags); issues (reads, comments,
`issue_write`, sub-issues); pull requests (reads, create/update, review
comments); Actions reads (`actions_get`, `actions_list`, `get_job_logs`).

Not offered, not switchable, not callable: deleting or creating repositories,
fork, file/branch writes (code changes belong to the agent's own checkout),
merge, branch update, workflow triggers, governance, notifications, gists,
Copilot assignment, and all account-wide search tools.

Why fixed rather than a configurable denylist: the user asked to rule out
harmful or mistaken configuration. A list the user can edit can be edited
wrongly. Per-tool switches inside the subset still work like any MCP tool.

Enforcement is in the runtime, not only the tool list:
- `EffectiveToolPolicy` disables any tool outside the subset, so `CallTool`
  refuses it even if a model guesses the name;
- the config API refuses to change a source's `preset` after creation, so the
  subset cannot be switched off by editing the source;
- `DiscoverSource` drops those tools from the catalog, so they never appear in
  the UI or profiles.

## Repository scope per MCP profile

`MCPProfile.github_repos` (`owner/repo`, case-insensitive) limits the GitHub
tools reached through that profile. Empty means unscoped; Default is never
scoped in the UI. `Runtime.CheckToolScope` runs in `MCPRuntimeAdapter.CallTool`
(the profile endpoint call path) and refuses a call whose `owner`/`repo`
arguments are missing or outside the list. Every subset tool except `get_me`
takes both arguments, which is why account-wide search is excluded rather than
rewritten.

There is no unscoped path: a connected MCP is never injected into model
requests (`mcp.md` §3), so every GitHub call comes through a profile.

## UI

- MCP Tools, Connect tools: a toggle "Any MCP | GitHub". GitHub asks only for
  a token and shows what is included. The built-in "GitHub (gh)" source is
  listed with the other built-in sources, with its switch off.
- MCP profile page (custom profiles, when a GitHub source exists): a
  "GitHub repositories" section with chips and an `owner/repo` field.

## Left for later

- Default scope from a Projects project's folders (needs the folder to repo
  mapping from Projects).
- Hosted-server GitHub Enterprise; use the built-in source with `GH_HOST`.
- Growing the built-in toolset toward the whole subset (commits, releases,
  trees, review comments, Actions reads) so the PAT path becomes optional.
- OAuth instead of PAT.

## Module boundary: `mcphub`

Tingly Box and Projects each carried a gh client and an MCP server core and
disagreed on credentials. The shared part is now `mcphub/`, its own Go module
at the bottom of the dependency graph: Tingly Box, Projects and Remote import
it; it imports no other Tingly module (`mcphub/Taskfile.yml` `boundary`,
`script/ci/checks/boundary-mcphub.sh`, the `test-mcphub` job).

```
tingly-box (root) ──┐                     ┌── mcphub/gh        gh runner: one REST call, Redact,
                    ├──► mcphub ◄─────────┤                    ErrUnavailable, EscapePath
projects ───────────┘                     ├── mcphub/tool      tool.Definition + Register: schema,
                                          │                    validation, result helpers
 root: mcp-github subcommand,             ├── mcphub/loopback  capability-URL server: Add/Revoke/
       github-builtin source,             │                    State/Close, temp mcpServers config
       preset + scope (unchanged)         └── mcphub/github    the built-in toolset (11 official
 projects: GitHub client (db Checks,                            names) and Serve over stdio
       Auth/Credential, remote host git),
       links, gate, the tool handlers
```

What is shared is what has no opinion about the host's data:

- `gh`: running `gh api` and keeping credentials out of output. Projects' `CLI`
  delegates its one `api` call here, so there is a single sign-in path and a
  single redaction list.
- `tool`: turning a definition into a validated MCP tool. A host that gates
  calls (Projects' coordinator turn) wraps its own handler before building the
  `Definition`; the core takes no hook and knows no thread, project or origin.
- `loopback`: the listener, the unguessable 32-byte paths, the temp config
  files. The host's per-key value (Projects' coordinator turn) rides along as
  opaque `State`.
- `github`: the built-in toolset and its `Client`, built on `gh`.

What stays in Projects, and why: the `github.Client` interface and `CLI`
(they fill `db.LinkChecks`, read GraphQL merge state, list PR files, and pair
with `Auth`/`Credential` and the tools' own git over https in `Remote`), the
links records, the approval/merge gate and the tool handlers. Each of those
needs Projects' database or its permission model; an interface for them in a
zero-dependency module would move the coupling, not remove it. The two GitHub
implementations (Projects' rich one, mcphub's small one) are deliberate: they
serve different callers and only the transport is common.

Hardening that the shared code carries: owner/repo are checked against GitHub's
name shapes before they become an API path; `get_file_contents` escapes the
path one segment at a time and refuses `.`/`..` segments; `create_pull_request`
with an empty `base` resolves the repository's default branch (GitHub requires
one); every result and error passes `gh.Redact`.

Versions: go-sdk is pinned to the same version in the root module, Projects and
mcphub (`go-deps` keeps them tidy and listed in `go.work`).
