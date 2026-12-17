# Guidance for Claude Code profiles

> Status: **proposed** (2026-12-17), not approved; nothing built. Research: `.research/claude-profile-guidance.md`.
> Related: `profile-duplicate.md`, `claude-profile-mcp.md`, `agent-config-ssot.md`, `ux-principles.md` (#3, #6, #8, #11).

## Context

Profiles run Claude Code with another set of models and plugins next to Default, from a terminal,
a Projects thread or a bot chat. The UI never says so, the guide's text claims profiles inherit
Default's model routing (they don't: a new profile starts with an empty rule), and creating one
leaves the user on the old page with a profile that cannot answer yet.

## Options

- **A. Fix copy only.** Correct the two "inherits model routing" texts, add one definition line to
  the create popover. Cheap; still no path from "created" to "working", users still meet an empty rule.
- **B. One guide, at the moments that matter (recommended).** Explain at creation, land on the
  profile with its Setup Guide open, and make the guide's steps match what a profile really needs.
  Reuses the existing popover, `ProfileSetupDialog`, `ConfigRow`, `DuplicateDialog`; no new component.
- **C. Profiles overview + docs page.** A card on the Default page comparing profiles (models,
  overrides, MCP, where used) and a docs article linked from it. Best for users with many profiles, but
  a new surface and a docs site we don't have; teaches away from the place the user is working.

## Decisions (proposed, option B)

0. **Info icon beside "New profile" (user-requested, cold start).** An always-visible info icon on the
   sidebar's "New profile" row (the row's own secondary action, `text.secondary`, like the pin button)
   opens a short popover in the create popover's style: *Claude Code profiles* — one lead line (run
   Claude Code with other models next to Default; Default stays as it is), three numbered steps
   (create → choose its models → start with `tingly-box profile <name>` or pick it in a Projects
   thread / a bot's chats), a note that `~/.claude/settings.json` is not changed, and a *New profile*
   button that opens the create popover. It replaces the row's hover tooltip ("Create a new Claude Code
   profile with custom settings"), so the row has one explanation, not two. Why: before the first
   profile exists the word means nothing, and the sidebar row is where users meet it; a hover
   tooltip is too small for "how to use". Always shown (not only with zero profiles), so users can
   come back to it (#10).
1. **Definition at creation.** The "New profile" popover gets one line: *Another Claude Code setup with
   its own models and plugins, next to Default. Start it from a terminal, a Projects thread or a bot chat.*
2. **Start with Default's models, on by default.** A checkbox in the popover; checked = the existing
   duplicate of `default` (`POST …/profiles/default/duplicate`), unchecked = today's empty profile. No
   backend change. Why: an empty profile is the main reason a first launch fails (#6 smart defaults).
3. **Land on the new profile, guide open.** Create navigates to `/agent/claude_code/profile/<id>?guide=1`;
   the page opens the Setup Guide once and drops the query.
4. **Setup Guide = three fact-driven steps.** Connect AI → *Choose this profile's model* (done when the
   profile's `cc` rule has a service; button scrolls to Model Rules) → Start (command + "or pick this
   profile for a Projects thread or a bot's chats").
5. **"What a profile changes" block in the guide**, replacing the wrong "inherits … model routing" line:
   *Its own*: Model Rules and slots, Plugins (incl. MCP profile). *From Default*: Claude Code settings,
   changed under Profile Overrides. *Not touched*: `~/.claude/settings.json`; the profile uses its own
   generated settings file.
6. **Correct Profile Overrides' empty subtitle**: *Uses the Default Claude Code settings. Add an override
   to change one for this profile only.*
7. **Default page with no profiles shows the row**, label *Profiles*: *None yet. A profile runs Claude Code
   with other models, side by side with this one.* + text button *Duplicate as profile* (existing dialog).
8. **Strings in i18n** (en, zh, ru), no hardcoded English; no new colours, no new components.

## Open questions

- zh term: unify on **方案** (as the nav already does) or on **Profile**? Proposed: 方案, and "MCP 方案"
  stays distinct as "MCP Profile" is in en.
- Should "Start with Default's models" also copy Default's plugins? Duplicate does today (flags are part
  of the snapshot); proposed: yes, keep one mechanism.
- A docs article (option C) later, if users ask; not part of this change.
