# Stacked PRs in the panel

> Status: **proposed**, nothing built. Recommendation: **show the stack and merge it from the panel** (the "medium" option below). Research, numbers and the audit are in [`.research/github-stacked-prs.md`](../../.research/github-stacked-prs.md). Builds on [github-tools.md](./github-tools.md), which covers the link record, the refresher and the thread tools' stack rules. This doc is about the human side only: the agent tools are not changed here.

## Context

- **GitHub has native stacks** (GA 2026-10).
  - A stack is a chain of PRs that the user has explicitly linked.
  - It merges bottom-up and atomically: merging PR *k* lands *k* and everything below it.
  - GitHub retargets and rebases the PRs above by itself.
  - A linked stack can only be merged through the asynchronous merge endpoint. The sync merge answers 403, and a base edit answers 422.
- **Stacks are common here.** About 1.5 stacks a day, carrying about a quarter of the PRs merged in December.
- **The user merges every stack on github.com.** They link the chain there and merge it within minutes (median 198 s).
- **The panel cannot help, and it misleads in three places** (audit screenshots below):
  1. Nothing shows that the PRs form a stack or in which order.
  2. Every PR in a stack says "can merge". The thread's Merge… dialog says "into main" for a PR whose base is another branch. The real outcome is a 403 on a linked stack, or a squash into the lower branch on an unlinked chain.
  3. A merged PR says "Merged" whether it reached main or a dead branch.

## Decisions (proposed)

1. **GitHub's stack is the source of truth.**
   - The existing PR read also asks for `stack { number size baseRefName }` and `stackEntry { position }` (GraphQL, read-only), and the link record keeps those four values. This is a few more fields in the same JSON, not a new table.
   - A chain that is not linked yet is still recognised from the `head`/`base` that each record already has.
   - *Why:* no extra request, and the panel agrees with what github.com shows.
2. **Show the stack where PRs already are; no new component.**
   - In Issues & PRs, the PRs of one stack sit together, top first like GitHub's stack map, under a one-line text label: "Stack · 3 PRs → main".
   - Each row gets "stack k/n" as one more muted word beside its state.
   - The details card gets a **Stack** field (`3 of 3 · #212 → #214 → #215 → main`). Its **Merge** line says what merges with the PR ("Can merge, together with #212 and #214 below it").
   - The card also gets **Open stack on GitHub** next to Open on GitHub.
   - A thread card's `+N` list keeps its rows, in stack order.
   - *Why:* this reuses the rows, the parts line and the details card, with no accent colour and no stack widget.
3. **A merged PR says where it landed.**
   - "on main" when it is merged and its base, or its stack's base, is the default branch. Otherwise "into ‹branch›, not on main".
   - Both are muted words in the parts line.
   - *Why:* this answers "did it reach main?" from data the panel already has. The second case is exactly the stranded-merge incident the `merge` tool now guards against.
4. **Merge a stack up to a PR from the panel, with a confirm.**
   - One action, **Merge stack up to here…**, in a stacked PR's details card. The thread's own **Merge…** turns into the same action when the thread's PR is in a stack.
   - The confirm reuses the Merge dialog:
     - the same two-choice list (Squash: one commit per PR; Merge commit);
     - the PRs that will land, bottom first, with their checks;
     - which PRs above stay open, and that GitHub will point them at main;
     - the button "Merge N PRs".
   - The server calls `PUT …/pulls/{n}/merge-async` and polls the result for a bounded time (`merged`, `enqueued`, `failed` with GitHub's message). It then refreshes the records.
   - The click is the approval, as it already is for the Merge dialog.
   - *Why:* it is the one step the user leaves the panel for. The endpoint is atomic, so the confirm can promise "all or none".
5. **An unlinked chain is linked as part of that merge.**
   - When the PRs chain but GitHub has no stack, the confirm says it will link them first (`POST /stacks`, bottom to top), then merge.
   - *Why:* this is what the user does on github.com today, right before merging. Merging an unlinked middle PR any other way lands it in the lower branch.
6. **A PR whose base is another open PR's branch never gets the plain "squash into main" dialog.**
   - It gets the stack confirm from decision 4.
   - *Why:* the current wording is wrong for every stacked PR.

## Rejected

- **Do nothing (open GitHub instead).** About a quarter of merges go through stacks, and today's panel states wrong facts about them (decision 6, decision 3).
- **Show-only (minimal).** It fixes the wrong facts, but the user still leaves for every stack merge, the single most frequent stack action. The extra cost over show-only is one endpoint and one dialog variant.
- **Retarget and rebase helpers (full).** GitHub retargets and rebases native stacks by itself, and there is no REST endpoint to rebase a stack. Rebasing a branch locally stays the thread's work.
- **A dedicated stack view or graph.** It is a new component, and the existing rows can carry the order.
- **Changing the agents' `merge` tool here.** It is out of scope. It keeps refusing stacked PRs (GitHub's 403) until it is moved to the async endpoint, which is a separate decision.

## Prototype (rough, DOM edits on the mock; en and zh)

Today:
- Issues & PRs: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-open-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-open-zh.png)
- Merged: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-closed-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-issues-closed-zh.png)
- Card `+3`: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-card-more-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-card-more-zh.png)
- Details: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-details-en.png)
- Merge dialog on the middle PR: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-merge-dialog-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/audit-merge-dialog-zh.png)

Proposed:
- Stack in Issues & PRs: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-issues-open-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-issues-open-zh.png)
- Where a merge landed: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-issues-closed-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-issues-closed-zh.png)
- Details card: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-details-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-details-zh.png)
- Stack merge confirm: [en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-confirm-en.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3178/proto-confirm-zh.png)

## Open questions

- **Linking an unlinked chain.** Should it be implicit in the merge (decision 5), or a separate "Link as stack" action shown before any merge?
- **While the async merge runs.** Should the panel show "Merging…" on each row until the poll ends, or only a toast? What should happen with `enqueued` (merge queue): show "queued" and let the refresher pick up the result?
- **A stack spanning two threads.** Issues & PRs groups by stack across the project. Should the thread page list the PRs of the stack that belong to other threads?
- **Default method.** Squash, matching the project's remembered Merge choice, or always ask?
