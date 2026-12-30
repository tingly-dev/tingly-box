# Claude Code profiles: what they do and where users get lost

Audit for `.design/claude-profile-guidance.md`, on `main` at `67214e4e1` (2026-12-17).

## 1. What a profile is (from the code)

A Claude Code profile is `typ.ProfileMeta` under scenario `claude_code`, id `p1`, `p2`, …,
routed as scenario `claude_code:<id>`. Next to the main config ("Default") it carries:

| Part | Own or inherited | Where |
|---|---|---|
| Model rules and slots | **Own.** A new profile gets one `cc` rule with **no services** (`newCCProfileRules`, `internal/config/profile.go`). There is no fallback to Default's rules (`MatchRuleByModelAndScenario` matches the exact scenario only). | Model Rules card, Slots row |
| Plugins / flags (Thinking, Vision Proxy, Web Tool) and MCP profile | **Own**, snapshotted on duplicate, never inherited (`.design/profile-duplicate.md`) | Plugins row |
| Claude Code settings (env such as compaction, max output tokens, `defaultMode`) | **Inherited** from what `agent apply` writes; a profile adds a delta (`Env`, `UnsetEnv`, `DefaultMode`) | Profile Overrides card |
| Connection (base URL, token) | Forced by the launcher | Connection card |
| `~/.claude/settings.json` | **Not touched.** A profile launch materialises `~/.tingly-box/claude/<id>--<name>/settings.json` and passes `--settings` (+ `--mcp-config`) | Start / Settings row |

Ways to use one:

- Terminal: `tingly-box profile <name|id>` (`internal/command/profile_launch.go`); `default` = the main config.
- Projects: per-project / per-thread profile picker (`components/claudeCode/ProfileSelect.tsx`), coordinator profile.
- IM bots: a bot's chats run under a chosen profile (`components/bot/CCProfileDialog.tsx`).
- Default page "Use profile": overwrite Default's routing with a copy of a profile.
- Any client: base URL `…/tingly/claude_code:<id>` (shown in the expanded connection card).

Ways to create one: sidebar "New profile" (name only, **empty** routing), "Duplicate as profile" icon
next to the Default title (copies Default's rules and flags), "Duplicate profile" on a profile page.

## 2. Where users get confused

1. **Nothing says what a profile is.** The sidebar popover is a bare name field; the Default page has an
   unlabeled duplicate icon; with zero profiles the "Use profile" row is hidden (`ClaudeCodeUseProfile`
   returns `null`). The concept only appears in IM's dialog subtitle.
2. **The copy contradicts the code.** The Setup Guide says "The profile inherits the main configuration
   and model routing" and Profile Overrides says "Fully inherits the main configuration and model routing",
   while the Model Rules card of the same page shows an empty rule ("No model rules yet" in mock).
   Routing is never inherited.
3. **A new profile does not work out of the box.** Its `cc` rule has no model, so `tingly-box profile <name>`
   starts Claude Code that gets no answer; the Setup Guide has no "choose a model" step (its comment
   assumes inheritance) and turns step 2 green only after a request arrives.
4. **Creating doesn't land anywhere.** `Sidebar.handleCreateProfile` refreshes the list and stays on the
   current page; the user has to find the new row.
5. **Two creation paths with different results** ("New profile" = empty, "Duplicate as profile" = copy of
   Default) and nothing tells them apart.
6. **Where it can be used is invisible.** The page only shows the terminal command; Projects and bots are
   not mentioned. The Settings tab shows a generated file path, but not that the user's own
   `~/.claude/settings.json` is left alone (a common worry).
7. **Vocabulary.** zh mixes 方案 (nav, "新建方案", "使用方案", "复制为方案") and "Profile"
   (Setup Guide, Profile Overrides). "MCP profile" (a tool set) sits on the same page as the Claude Code
   profile ("MCP: None" chip).

Screens (before / prototype) were sent with the thread report; they live in the project library
`outputs/design-guidance-for-claude-profi/`.

## 3. Borrowed ideas

- Named configurations with a one-line "what this is" at the point of creation (VS Code profiles,
  AWS CLI named profiles): the definition sits in the create dialog, not in docs.
- A checklist whose steps turn green from facts (our own Claude Code Quick Start and `ProfileSetupDialog`).
- "What's shared / what's separate" tables (VS Code profile contents) → our "What a profile changes" block.
