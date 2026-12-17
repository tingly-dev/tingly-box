# Guidance for Claude Code profiles

> Status: **decided and built** (2026-12-17). Research: `.research/claude-profile-guidance.md`.
> Related: `profile-duplicate.md`, `claude-profile-mcp.md`, `agent-config-ssot.md`, `ux-principles.md` (#3, #6, #8, #10, #11).

## Context

Profiles run Claude Code with another set of models and plugins next to Default, from a terminal,
a Projects thread or a bot chat. The UI never said so; the guide claimed a profile inherits Default's
model routing (it doesn't: rules are per scope, and an empty profile has one rule with no model); and
creating one left the user on the old page with a profile that could not answer yet.

## Decisions

1. **Info icon beside "New profile".** An always-visible info icon on the sidebar row (the row's
   secondary action, `text.secondary`, like the pin button) opens a popover in the create popover's
   style: a lead line (other models next to Default; Default unchanged), three steps (create → choose
   its models → `tingly-box profile <name>` or pick it in a Projects thread / a bot's chats), a note that
   `~/.claude/settings.json` is not changed, and a *New profile* button that opens the create popover.
   It replaces the row's hover tooltip. Why: before the first profile exists the word means nothing,
   and the sidebar row is where users meet it; a tooltip is too small for "how to use". Shown even when
   profiles exist, so users can come back to it.
2. **Definition in the create popover**, one line under the title.
3. **"Start with Default's models", ticked by default.** Ticked = `POST …/profiles/default/duplicate`
   (Default's rules and plugins, `profile-duplicate.md`); unticked = the empty profile. No backend
   change. Why: an empty rule is the main reason a first launch fails.
4. **Every creation lands on the new profile with its Setup Guide open** (`?guide=1`, dropped after
   reading): the sidebar popover and all Duplicate dialogs (`useDuplicateProfile`).
5. **Setup Guide = three steps that tick from facts**: Connect AI (a credential provider exists) →
   *Choose this profile's model* (one of the profile's rules has a service; the button scrolls to Model
   Rules) → Start (a request arrived; the command plus "or pick it for a Projects thread or a bot's
   chats").
6. **"What a profile changes" block in the guide**, replacing the "inherits … model routing" line:
   *Its own*: Model Rules and slots, Plugins (incl. MCP profile). *From Default*: Claude Code settings,
   changed under Profile Overrides. *Not touched*: `~/.claude/settings.json`.
7. **Profile Overrides says what it is about**: empty subtitle *Uses the Default Claude Code settings…*;
   the restore toast no longer mentions model routing.
8. **Default page with no profiles shows a *Profiles* row**: one line on what a profile is and a
   *Duplicate as profile* button (the existing dialog). With profiles it is the "Use profile" row as before.
9. **zh uses one word, 方案**, for a Claude Code profile (nav, guide, overrides card: 方案覆盖).
   "MCP Profile" stays as is: a different thing.
10. Existing components and theme tokens only; no new colours.

## Rejected

- Copy fixes only: still no path from "created" to "working".
- A profiles overview card plus a docs article: a new surface, no docs site to link, and it teaches
  away from where the user works.
- Showing the info icon only while there are no profiles: users come back to "how do I start it".

## Open questions

- A docs article, if users ask for more than the popover and guide.
