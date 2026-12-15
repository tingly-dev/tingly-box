# Stacked PRs in the panel

> Status: **decided and built** (the "medium" option: show the stack, and merge it up to a PR from the panel). Research, numbers and the audit are in [`.research/github-stacked-prs.md`](../../.research/github-stacked-prs.md). Builds on [github-tools.md](./github-tools.md), which covers the link record, the refresher and the thread tools' stack rules. This doc is about the human side only: the agents' `merge` tool is unchanged.

## Context

- **GitHub has native stacks** (GA 2026-10).
  - A stack is a chain of PRs that someone has explicitly linked.
  - It merges bottom-up and atomically: merging PR *k* lands *k* and everything below it.
  - GitHub retargets and rebases the PRs above by itself.
  - A linked stack can only be merged through the asynchronous merge endpoint. The sync merge answers 403, and a base edit answers 422.
- **Stacks are common here.** About 1.5 stacks a day, carrying about a quarter of the PRs merged in 2026-12.
- **The user used to merge every stack on github.com.** They linked the chain there and merged it within minutes (median 198 s).
- **Before this, the panel misled in three places:**
  1. Nothing showed that the PRs form a stack or in which order.
  2. Every PR in a stack said "can merge". The thread's Merge… dialog said "into main" for a PR whose base is another branch. In fact a linked stack got a 403, and an unlinked chain squashed into the lower branch.
  3. A merged PR said "Merged" whether it reached main or a dead branch.

## Decisions

1. **GitHub's stack is the source of truth.**
   - The PR read (GraphQL) also asks for `stack { number size baseRefName }`, `stackEntry { position }` and the repository's `defaultBranchRef`. The link record keeps them as `stack`, `default_branch` and, once merged, `merged_into`. These are a few more fields in the same JSON column, not a new table.
   - A chain nobody linked yet is recognised from the `head`/`base` that each record has: open PRs only, with no guessing at a fork (two PRs on one branch).
   - Only a full read sets or clears `stack`. A tool's REST answer says nothing about stacks, which is not the same as "in none".
   - *Why:* no extra request, and the panel agrees with github.com.
2. **Show the stack where PRs already are; no new component.**
   - In the Threads tab's Issue & PR view (across the project's threads, one row per PR with its threads listed under it), an open stack's PRs sit together, top first like GitHub's stack map, under a one-line text label: "Stack · 3 PRs → main".
   - Each open PR of a stack gets "stack k/n" as one more muted word in its parts line. This applies on that tab, in a card's `+N` list (in stack order) and in the composer strip.
   - The details card gets:
     - a **Stack** field (`2 of 3 · #214 → #215 → #216 → main`, plus "not linked on GitHub yet" for a chain);
     - a **Merges with** field (the open PRs below it);
     - **Merge stack up to here…**;
     - **Open stack on GitHub**, which opens the top PR, where GitHub's stack map shows the whole stack.
   - *Why:* this reuses the rows, the parts line and the details card, with no accent colour and no stack widget.
3. **A merged PR says where it landed.**
   - `merged_into` is the stack's base for a stacked PR (GitHub leaves an upper PR's base on the branch below), and the PR's own base otherwise.
   - The row says "on main" when that is the default branch, else "into ‹branch›, not on main". Both are muted words.
   - *Why:* this answers "did it reach main?" with no commit search. The second case is the stranded-merge incident that the `merge` tool now guards against.
4. **Merge a stack up to a PR from the panel, with a confirm.**
   - The confirm is a variant of the Merge dialog, with the same header and two-choice list:
     - **Squash**: one commit per PR;
     - **Merge commit**.
   - It lists:
     - the PRs that will land, bottom first, with their checks;
     - the PRs above that stay open, which GitHub points at the base and rebases;
     - the button "Merge N PRs".
   - Squash is always the default, because it matches how this repository merges.
   - The server calls `PUT …/pulls/{n}/merge-async`. When the answer is `pending`, it reads the result **once** after a bounded wait (6 s), with no polling loop.
   - The outcome, as the panel shows it:
     - `merged`: a toast, and the PRs that went in are read again for every thread that records them, so their rows turn merged and the coordinator hears about it as with any merge on GitHub;
     - `enqueued`: a toast;
     - `pending`: a toast; GitHub finishes the merge, and the next reading shows it;
     - `failed`: the dialog stays open with GitHub's reason.
   - The click is the approval, as it already is for the Merge dialog.
   - The async client (`MergeAsync`, `MergeAsyncResult`, `MergeAsyncOnce`) stays independent of the panel, so the agents' tool can use it later.
   - *Why:* it is the one step the user used to leave the panel for. The endpoint is atomic, so the confirm can promise "all or none".
5. **An unlinked chain is linked as part of that merge.**
   - When the PRs chain but GitHub has no stack, the confirm says so, and the merge links the whole chain first (`POST /stacks`, bottom to top), then merges.
   - If GitHub refuses the link, nothing is merged.
   - *Why:* this is what the user did on github.com right before merging. Merging an unlinked middle PR any other way lands it in the lower branch.
6. **A thread's PR that sits on another branch, or in a stack, gets the stack confirm from its Merge… button.**
   - It never gets the plain "squash into main" dialog.
   - *Why:* that wording was wrong for every stacked PR.

## Rejected

- **Do nothing (open GitHub instead).** About a quarter of merges go through stacks, and the panel stated wrong facts about them.
- **Show-only (minimal).** It fixes the wrong facts, but the user still leaves for every stack merge, which is the most frequent stack action.
- **Retarget and rebase helpers (full).** GitHub retargets and rebases native stacks by itself, and there is no REST endpoint to rebase a stack. Rebasing a branch locally stays the thread's work.
- **A dedicated stack view or graph.** It is a new component, and the existing rows can carry the order.
- **Polling the async merge until it ends.** It spends the request budget while the panel waits. A single bounded read, followed by the refresher, says the same.
- **Changing the agents' `merge` tool here.** It is a separate decision. The tool keeps refusing stacked PRs (GitHub's 403) until it adopts the async client.

## Screenshots (mock, en and zh)

As built:
- Issues & PRs: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-issues-open-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-issues-open-zh.png)
- Details: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-details-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-details-zh.png)
- Confirm: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-confirm-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-confirm-zh.png)
- Result toast: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-done-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-done-zh.png)
- Where merges landed: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-issues-closed-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/impl-issues-closed-zh.png)

Before (the audit):
- [Issues & PRs](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-open-en.png)
- [merged](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-closed-en.png)
- [Merge dialog on a middle PR](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-merge-dialog-en.png)

## Open questions

- **A row while GitHub merges.** Should a row say "merging…" or "queued" after a `pending` or `enqueued` answer, instead of only a toast?
- **A stack spanning two threads.** Issues & PRs groups a stack across the project. A thread's own strip shows only the PRs that thread records.
