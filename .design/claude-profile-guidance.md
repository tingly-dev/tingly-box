# Guidance for Claude Code profiles

> Status: **decided and built** (2026-12-17). Research: `.research/claude-profile-guidance.md`.
> Related: `profile-duplicate.md`, `claude-profile-mcp.md`, `ux-principles.md` (#8, #10, #11).

## Context

Profiles run Claude Code with another set of models and plugins next to Default, from a terminal,
a Projects thread or a bot chat. Nothing in the UI said so: on a cold start the sidebar's
"New profile" row is the first and only place a user meets the word.

## Decision

**One info icon beside "New profile", nothing else.** The icon is always visible on the sidebar row
(the row's secondary action, `text.secondary`, like the pin button) and opens a popover in the create
popover's style:

- a lead line: other models next to Default, e.g. a low-cost model for routine work; Default unchanged;
- three steps: create one (or duplicate Default to start from its models) → choose its models in the
  profile's Model Rules → start it with `tingly-box profile <name>`, or pick it in a Projects thread /
  a bot's chats;
- a note that `~/.claude/settings.json` is not changed;
- a *New profile* button that opens the create popover.

It replaces the row's hover tooltip, so the row has one explanation. Why: the guidance has to be where
the word first appears, and a tooltip is too small for "how to use". Always shown, so users can come
back to it. Strings in en / zh / ru; existing components and theme tokens only.

## Rejected

- Reworking the create popover ("Start with Default's models"), opening the Setup Guide after create,
  a three-step Setup Guide with a "What a profile changes" block, a *Profiles* row on Default, and a zh
  wording sweep: built and reviewed, then dropped as too much for the problem; one entry point is enough.
- A profiles overview card plus a docs article: a new surface, no docs site to link.

## Open questions

- The Setup Guide and the Profile Overrides card still say a profile inherits Default's *model
  routing*; it does not (a profile's rules are its own, `.research/claude-profile-guidance.md` §2).
  A copy-only fix is pending a decision.
