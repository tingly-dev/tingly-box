# The coordinator's view: where work stands, without a thread

> Status: **built**. Builds on [mcp-tools.md](./mcp-tools.md) (the tool table, golden files, the coordinator's tool budget) and [github-tools.md](./github-tools.md) (the thread's `view`, the PR record).

## Context

The coordinator has no checkout and no shell. It saw git and PR state only as stored facts: `commits_ahead` / `files_changed` / `uncommitted` on a thread (written when a turn settles), the PR record (state, CI, merge state, read by the refresher), and the facts of a `pr_merged` / `pr_closed` event. To learn anything else (is #N merged, did a stacked PR land on main after a squash, what does a branch change, does it conflict, which check failed, which PR a commit is in) it had to message or start a thread: a whole Claude Code turn for what is one GitHub read or a few git commands.

## Decisions

- **The coordinator gets `view`, the read threads already have, not a tool of its own.** One read verb on both sides keeps the tool shape of [github-tools.md](./github-tools.md) (one read, writes separate, no `action` argument) and adds one name to the coordinator, not a new concept. The two sides share the name and the GitHub reading; the coordinator's has inputs of its own because it has no checkout: `number`, or one of `thread_id`, `branch`, `commit`, plus optional `repo` and `base`. `get_thread` stays the database-only transcript read.
- **`number` reads GitHub exactly as a thread's `view` does**: one request, the same 30-second reuse, any issue or PR of the repository (recorded or not). When a thread recorded the item, it reads as that thread, so the record and the card take the reading. Its repository is the recording thread's directory, else `repo`, else the primary directory. For a PR it then adds what local git says about the PR's branch (below), without repeating the record.
- **`thread_id`, `branch`, `commit` are local git only**: no GitHub request. A thread's PR records are shown with their age, failing checks by name; `number` is how to read one now. The description says never to repeat a read to wait for a change: the coordinator gets GitHub events.
- **Origin is fetched first, at most once a minute per repository.** `git fetch --no-tags --no-write-fetch-head origin`, 20 s timeout, no prompt (`nonInteractiveEnv`), no hook (`core.hooksPath` emptied), one at a time per repository. A failure is reported and the answer says the refs may be stale. The base is compared as origin has it (`origin/main`), the head as the local branch has it, since unpushed commits are the thread's work too.
- **"Landed" means merging the branch changes nothing in the base.** `git merge-tree --write-tree base head` gives the tree a merge would make; if it equals the base's tree, every change of the branch is in the base. This catches squash merges and cherry-picks, which ancestry misses, and the same run answers "conflicts with the base" with the files.
- **Read-only, including the object store.** The merge check writes its trees to a temporary object directory with the repository's objects as an alternate, removed after. The only change to a repository is origin's remote-tracking refs, through the fetch. Arguments never reach git as options: branch names pass `check-ref-format` and must not start with `-`, a commit is 4–64 hex digits, refs are passed fully qualified.
- **Bounded output.** At most 20 commits, 30 files, 10 uncommitted paths, 10 conflicting files and 10 branches holding a commit, each with a count of the rest; the git part is capped at 8000 characters. It is wrapped as `trust="relay"`: commit subjects and file names are a thread's words.
- **The coordinator is told to use it.** The description and a rule in the coordinator's prompt send git and PR questions to `view` instead of to a thread; the `pr_merged` / `pr_closed` rule checks what is left with it. The coordinator's tool list limit was raised to 16500 bytes for it (about 840 bytes).
- **Both sides' `view` names failing checks** (from the reading's check rollup), not only `checks: failing`.

## Rejected

- A separate `git_status` tool: a second read verb for the same question "where does this stand"; and it could only reach PRs a thread had recorded.
- Extending `get_thread`: slows the most common read, and cannot start from a PR, branch or commit.
- Running the comparison on every turn settle and storing it: most of it is never read, and stored facts go stale.
- Arbitrary `git` arguments: a shell by another name.

## Not done

- No diff content (file names and counts only).
- A thread's `view` does not take `branch` or `commit`: a thread has its own shell.

## Open

- Whether a thread's stored `commits_ahead` should be refreshed from this read.
