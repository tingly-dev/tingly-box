# Coordinator's git and PR read (`git_status`)

> Status: **built**. Builds on [mcp-tools.md](./mcp-tools.md) (the tool table, golden files, the coordinator's tool budget) and [github-tools.md](./github-tools.md) (the PR record and its refresh).

## Context

The coordinator has no checkout and no shell. Before this tool it saw git and PR state only as stored facts: `commits_ahead` / `files_changed` / `uncommitted` on a thread (written when a turn settles), the PR record (state, CI, merge state, read by the refresher), and the facts of a `pr_merged` / `pr_closed` event (`commits_after_merge`, `unpushed_commits`). To learn anything else (did a stacked PR land on main after a squash, what does a branch change, does it conflict, which check failed, which PR a commit is in) it had to message or start a thread. That costs a whole Claude Code turn for what is a few git commands.

## Decisions

- **One new read tool, not more fields on `get_thread`.** `get_thread` is a transcript read that only reads the database and is called often. Adding a fetch and about eight git processes would slow every call, and the questions are not all about a thread: a PR number, a branch or a commit is also a starting point. A separate read keeps `get_thread` cheap and fits the tool shape of [github-tools.md](./github-tools.md) (one read per verb, no `action` argument: the four inputs name *what* to read, the answer has the same shape).
- **Inputs: exactly one of `thread_id`, `pr`, `branch`, `commit`**, plus optional `repo` (directory for a branch or commit), `base` (compare against another branch, for stacks) and `refresh`. A PR is looked up in the threads' records only (its `head` and `base` as GitHub last said); the coordinator still has no GitHub read of arbitrary PRs.
- **Local git is the source; origin is fetched first, at most once a minute per repository.** `git fetch --no-tags --no-write-fetch-head origin`, 20 s timeout, no prompt (`nonInteractiveEnv`), no hook (`core.hooksPath` emptied), one fetch at a time per repository. A failed fetch is reported and the answer says the refs may be stale. The base is compared as origin has it (`origin/main`), the head as the local branch has it, since unpushed commits are the thread's work too.
- **"Landed" means merging the branch changes nothing in the base.** `git merge-tree --write-tree base head` gives the tree a merge would make; if it equals the base's tree, every change of the branch is already in the base. This catches squash merges and cherry-picks, which ancestry (`merge-base --is-ancestor`) misses, and it is the same run that answers "conflicts with the base" and names the conflicting files.
- **Read-only, including the object store.** The merge check writes its trees to a temporary object directory with the repository's objects as an alternate, removed after. The only change the tool makes to a repository is origin's remote-tracking refs, through the fetch. Arguments never reach git as options: branch names pass `check-ref-format` and must not start with `-`, a commit is 4–64 hex digits, and refs are passed fully qualified.
- **PR checks come from the record**, failing checks by name. `refresh=true` reads the thread's PRs from GitHub first through the existing manual refresh, so the card's throttle (30 s per item) and rate-limit floor apply; the description says not to call it repeatedly to wait: the coordinator waits for GitHub events, it does not poll.
- **Bounded output.** At most 20 commits, 30 files, 10 uncommitted paths, 10 conflicting files and 10 branches holding a commit, each with a count of the rest, and 8000 characters in all. The answer is wrapped as `trust="relay"`, since commit subjects and file names are a thread's words.
- **The coordinator is told to use it.** The tool description and a rule in the coordinator's prompt send git and PR questions here instead of to a thread; the `pr_merged` / `pr_closed` rule checks what is left with it. The coordinator's tool list limit was raised to 16500 bytes for it (about 840 bytes).

## Rejected

- Extending `get_thread`: slows the most common read, and cannot start from a PR, branch or commit.
- A tool per question (`branch_diff`, `pr_checks`, …): more names and tokens for one read.
- Running the comparison on every turn settle and storing it: most of it is never read, and stored facts go stale.
- Arbitrary `git` arguments: a shell by another name.

## Not done

- No GitHub read of a PR no thread has recorded, and no diff content (file names and counts only).
- No annotation (`readOnlyHint`): the tool table has no field for it yet.

## Open

- Whether a thread's stored `commits_ahead` should be refreshed from this read.
