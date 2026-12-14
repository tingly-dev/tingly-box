# GitHub stacked pull requests: what the API offers, and what the Projects panel shows

Research for [projects/.design/stacked-prs.md](../projects/.design/stacked-prs.md). Checked on 2026-12-13 against the official GitHub docs and changelog, the live API on `tingly-dev/tingly-box` (read-only calls with the `gh` OAuth token Projects uses), and the Projects mock UI.

## 1. GitHub's native stacks

| Date | What |
|---|---|
| 2026-07-30 | Stacked PRs in public preview, for all repositories ([changelog](https://github.blog/changelog/2026-07-30-stacked-pull-requests-are-now-in-public-preview/)) |
| 2026-10-01 | Async merge API GA: "the only merge API that supports stacked pull requests" ([changelog](https://github.blog/changelog/2026-10-01-github-async-merge-api-generally-available/)) |
| 2026-10-06 | Stacked PRs GA on all github.com plans. Adds: Rebase stack keeps approvals and signs commits; a stack enters the merge queue as one group; GitHub retargets the stack when its base branch is deleted ([changelog](https://blog.github.com/changelog/2026-10-06-stacked-pull-requests-generally-available/)) |

Main docs: [About stacked PRs](https://docs.github.com/en/pull-requests/get-started/about-stacked-prs), [reference](https://docs.github.com/en/pull-requests/reference/stacked-pull-requests), [merging](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/merging-stacked-pull-requests), [creating](https://docs.github.com/en/pull-requests/how-tos/create-pull-requests/creating-stacked-pull-requests), [managing](https://docs.github.com/en/pull-requests/how-tos/create-pull-requests/managing-stacked-pull-requests), [troubleshooting](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-stacked-pull-requests), [APIs and webhooks](https://docs.github.com/en/pull-requests/reference/stacked-pull-requests-apis-and-webhooks).

**A stack is linked explicitly. A chain of bases alone is not a stack.** A stack is two or more PRs in one repository. The bottom PR targets the trunk, and each PR above it targets the branch of the PR below. When PRs already chain like that, the website shows a **recommendation banner**, and the user confirms it to link them. A stack can also be created from the CLI (`gh stack`) or the REST API. Cross-fork stacks are not supported.

**Merging:**
- Merging goes **bottom-up**. Merging PR *k* lands *k* and every unmerged PR below it, as one atomic operation: all of them merge (or enter the queue), or none do.
- A PR in the middle cannot merge alone.
- The PRs above stay open, and GitHub **retargets and rebases them automatically**.
- Squash makes one commit per PR on the base, so *n* PRs give *n* commits.
- Requirements are those of the **stack base**: reviews, checks and CODEOWNERS, for the PR and for every PR below it. History must be linear. If it is not, the merge box offers **Rebase stack**, and the CLI has `gh stack rebase`.
- If a merge fails partway (it stops at the failing PR), the PRs below stay merged and the failing PR and those above it stay open.
- Auto-merge on a stacked PR covers it and every PR below it.

### API (REST version `2026-03-10`; read calls also work without the header)

- **Read a stack.**
  - A PR resource has a `stack` object: `{id, number, size, position, base:{ref, sha}}`, or null when the PR is not in a stack.
  - GraphQL `PullRequest.stack` (`number`, `size`, `baseRefName`, `entries`) and `PullRequest.stackEntry` (`position`) are read-only. There are no stack mutations.
  - REST: `GET /repos/{o}/{r}/stacks[?pull_request=N]` and `GET /repos/{o}/{r}/stacks/{number}`. Each returns `open`, `base.ref`, and `pull_requests[]` with `number`, `state`, `draft`, `merged_at`, and `head`/`base`.
- **Create, extend or dissolve a stack.**
  - Create: `POST /stacks {pull_requests:[bottom…top]}`. Each PR's base must equal the head of the PR before it. Unknown PRs or an invalid chain give 422.
  - Extend: `POST /stacks/{n}/add`.
  - Dissolve: `POST /stacks/{n}/unstack`. It removes the unmerged PRs; merged and queued PRs stay.
  - The docs list no endpoint to reorder a stack or to rebase it from the server. Rebase stack exists only on the website and in the CLI.
- **Merge.**
  - Request: `PUT /repos/{o}/{r}/pulls/{n}/merge-async` with `{sha?, merge_method?, merge_action?: default|direct_merge|merge_queue, commit_title?, commit_message?, bypass_rules?}`.
    - On a stacked PR it merges every open PR below it as well.
    - Answers: 202 with a `uuid` (accepted), 200 (already merged or queued), 400 (not mergeable on basic state, such as a draft or a closed PR), 409 (another async merge is pending) or 422.
    - Branch rules are only checked when the merge runs.
  - Poll: `GET …/pulls/{n}/merge-async/{uuid}` returns `pending`, `merged`, `enqueued` or `failed` with a message. Results are kept for 24 h.
  - The legacy `PUT …/pulls/{n}/merge` cannot merge a stacked PR.
- **Webhooks.** The `pull_request` payload has `stack`, and since GA there is a `stacked` action.
- **Permissions.** The REST pages do not state fine-grained permissions for `merge-async` (list stacks: "Pull requests" read; create: "Pull requests" write).

### What our token can do (checked)

- Projects reaches GitHub through `gh api` with the user's OAuth token, which has the scopes `repo`, `workflow`, `read:org` and `gist`.
- `GET /stacks` and the PR `stack` field both answered. No write call was made for this research.
- The classic `repo` scope covers pull-request writes. `POST /stacks` worked with it on 2026-12-14 (it linked three of our PRs, answering the full stack object). `merge-async` is expected to work the same way but has not been tried here.
- Seen in earlier threads (2026-12-10, from the agentboot stack):
  - the sync merge on a stacked PR gave **403** "use the asynchronous merge endpoint";
  - a base edit on a stacked PR gave **422**.

## 2. How often stacks happen here

- **Since 2026-08-27:** `GET /stacks` lists **68** stacks in `tingly-dev/tingly-box`.
- **Monthly:**

  | Month | Stacks |
  |---|---|
  | Aug | 2 |
  | Sep | 11 |
  | Oct | 11 |
  | Nov | 25 |
  | Dec 1–13 | 19 |

- **Dec 1–13:** 19 stacks with 58 PRs, out of 255 merged PRs. That is about 1.5 stacks a day, and **about 23 % of merged PRs land through a stack**.
- **Sizes:** 2 PRs (26 stacks), 3 (16), 4 (13), 5–7 (7), 9–11 (6).
- **When the user links a stack:** the median gap between creating the stack and the first merge is **198 s**. 37 of 67 stacks were merged within 5 minutes of being created. So the user links a stack on GitHub right before merging it, not while working on it.
- **Example:** the four-PR agentboot stack 3146 (PRs 3136 → 3138 → 3140 → 3141) was linked at 07:55:01 and merged at 07:55:27–29. Each PR became its own squash commit on main.
- **"Merged into base" is literal.** After a stack merge, the upper PRs keep their old base (`base.ref` = the lower branch) and `merge_commit_sha` is null. The stack object says `base.ref = main`. So "did it reach main" can be read as "merged, and its stack's base is the default branch", with no commit search.

## 3. Audit: what the panel shows for a stack today

Mock: a three-PR chain in thread "Cache idempotency keys in Redis": 212 (→ main), 214 (→ 212's branch) and 215 (→ 214's branch), all open with checks passing. There is also a merged pair: 201 (→ main) and 203 (→ 201's branch). The screenshots were taken with a temporary edit to the mock (not committed), at 1440×900 @2x, in en and zh. They are on `pr-assets` under `pr3178/` (links in the design doc).

| Question | Today | Shot |
|---|---|---|
| Is the stack order visible? | **No.** Issues & PRs sorts by kind and recency. The three PRs come out top-first by chance (newest first), interleaved with unrelated PRs, and nothing says they belong together. A card shows one pill (the newest open PR) plus `+3`, and the `+3` card has the same flat list. Head and base are stored on each link but never shown, except as the base name in the conflict badge. | `audit-issues-open-*`, `audit-card-more-*` |
| Does a stacked PR look mergeable when it isn't? | **Yes.** All three say "can merge" (GitHub's `mergeStateStatus` per PR). Opening Merge… on the thread's own PR (214, the middle one) says "Squash-merge the PR on GitHub into **main**", because the dialog uses the thread's base branch, not the PR's. In fact: on a linked stack, the sync merge returns 403. On an unlinked chain it squashes 214 into 212's branch, not main, with no warning while 212 is still open (the existing guard only refuses once 212 has merged). | `audit-details-*`, `audit-merge-dialog-*` |
| Can the user see that a "merged into base" PR reached main? | **No.** Every merged PR shows the same "Merged", whether it landed on main or in a dead branch. The panel never says "into X". | `audit-issues-closed-*` |

The mock's merge draft uses the first open PR's words (212), not 214's. That is a quirk of the mock, not of the product.
