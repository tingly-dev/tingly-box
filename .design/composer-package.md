# @tingly/composer: one message box for Projects and Tingly Design

Status: **implemented** (2026-12-31). Code: `frontend/packages/composer/`.

## Why

Projects' composer (`Composer.tsx`) was the better message box, and Tingly
Design (TD) had re-made it value by value in its own `RequestBar`. The two drifted
with every change. The composer is now its own private workspace package with
no Projects or Design logic. Projects wraps it. TD copies it unchanged with its
sync script (`packages/ui/scripts/sync-tingly-box.mjs`, the same one that copies
`@tingly/ui`) and adds Design's parts as extensions. The two boxes are the same
code, and differ only in what each host plugs in.

## What is in the core

Multi-line input (grows to 6 rows on a phone, 14 otherwise). Enter sends on
desktop; on a phone Enter adds a line and Ctrl/⌘+Enter sends. An IME's Enter
never sends, and a send never runs twice. The core also has:

- Send, stop and sending states.
- Sending while a turn runs, and the Insert / Next turn menu (`sendModes`, Alt+Enter).
- Attachments by pick, paste or drop. `attach` is called at once and the chips
  spin until it resolves.
- A per-file size check before upload (`maxUploadBytes`).
- A long paste becomes a text file.
- The `/` menu and the `+` menu (`slashCommands`, `commands`, `manageCommands`).
- Up/Down history (`history`, `historyKey`, from `@tingly/ui`'s `useInputHistory`).
- A suggested next prompt as ghost text (`suggestion`).
- The `/btw` side question (`onBtw`, `btwAction`).
- Controlled or uncontrolled text (`text`, `onTextChange`, `seed`, `keepUntilSent`, `onAccepted`).
- Three layouts:
  - one inline row;
  - the thread grid, where `+` and send drop below the text once it no longer fits one line;
  - the toolbar row.

## Extension points

| Prop | Where it draws or what it does |
|---|---|
| `context`, `contextCollapsible`, `contextLabel` | A row above the text, inside the card (Projects: profile and permission pickers; TD: the request's target and the bar's tools). |
| `leftSlot` | Toolbar start, or under the card in the thread layout. |
| `modelSlot` | A row under the card; setting it chooses the thread layout. |
| `toolbarEnd` | The toolbar's end, before send (Projects: model and effort pickers). |
| `commands`, `manageCommands` | The commands and the editor item, with the host's own (translated) words. |
| `btwAction(id)` | Beside a side answer (Projects: the bookmark). |
| `attach`, `accept`, `maxUploadBytes`, `maxFiles`, `attachBlocked` | Where files go, which kinds, how large, how many. |
| `rows`, `minRows`, `maxRows`, `ariaLabel` | A fixed height (a dragged band) or the grow range; the box's name when it is not the placeholder. |
| `onKeyDown(e) → boolean` | The host's keys come first; `true` stops the composer's handling. |
| `onReadyChange(ready)`, `attachSeed` | The stored files as they change (added, taken off, sent); a host that remounts the box keeps them and seeds them back. |
| `onFocusChange`, `inputRef`, `className` | Focus for the host, its handle on the box, its class on the root. |

Stable classes on the parts are part of the contract (TD's e2e uses them):
`composer-card`, `send` (`ready` when it can send), `send stop`, `attach-chip`
with `name` and `x`, and `composer-plus`.

**Interface rule: only add.** A prop or class that exists keeps its meaning. TD
copies the core, so a change of meaning would break TD's shell at its next sync.

## Strings

The core reads the `composer` namespace (`src/locales/{en,zh,ru}.ts`, flat
keys). The host app loads it lazily like `projects` (`src/i18n/index.ts`,
`features/projects/projectsHost.ts`), and the standalone Projects app bundles it
(`packages/projects/src/i18n/index.ts`). Built-in command words, skill tags and
"Manage skills" are Projects', so they stay in `projects` (`composer.*`).
`tKeyCoverage.test.ts` checks every namespace.

## Dependency direction

`@tingly/composer` depends on MUI, `@tingly/ui` and react-i18next only. Projects
depends on it; it never imports Projects. Primitives Projects uses elsewhere too
(`ControlTooltip`, `DisclosureChevron`) live in `@tingly/ui`, not here, so a future
transcript package does not depend on the composer. Its sizes live in `src/tokens.ts`, and
Projects' `chatTokens` reads the composer's entries from there.

`ComposerAttachment`'s `{ name, path }` goes unchanged into the conversation record
(`TranscriptAttachment`); the two field names are a contract.
