# Composer `+` entry

> Status: **implemented** (2026-12-16). One `+` button and one menu for every
> message box. Code: `frontend/packages/composer/src/ComposerPlusMenu.tsx`
> (button + menu, in @tingly/composer, see [composer-package.md](./composer-package.md)), wired by its `Composer.tsx`;
> regression tests in `frontend/packages/projects/src/components/ComposerPlusMenu.test.tsx`. Related: [custom-composer-commands.md](./custom-composer-commands.md)
> (the commands in the menu), [projects-attachments.md](./projects-attachments.md) (what attaching does).

## Rule

- Every composer that offers anything to add shows the **same `+`** (Tabler
  `IconPlus`, small `IconButton`, `text.secondary`), at the start of its row,
  with the same tooltip ("Add to the message") and `aria-haspopup="menu"`.
- Clicking it (or Enter/Space on it) **always opens the same menu**
  (`ComposerPlusMenu`): the commands first when the host runs slash commands,
  then a fixed action area — **Attach files** when the host takes files,
  **Manage skills** when it can edit them. A composer shows only the items it
  offers; nothing is added to a surface that did not have it.
- With nothing usable in the menu (files blocked, no commands) the `+` is
  disabled and its tooltip gives the reason (e.g. "Choose a folder first").
  When commands remain but files are blocked, the Attach row is disabled and
  says why inside the row (a disabled item shows no hover title).
- A host that takes neither files nor commands shows no `+` at all.
- Drop and paste keep attaching directly; they do not go through the menu.
- The menu is never wider than the screen (`calc(100vw - 32px)`): on a phone
  the command rows shrink, descriptions cut first, instead of running off the
  left edge. The phone shell's larger tap target for the `+` comes from its
  CSS layer, not from this component.

## Inventory (all render `Composer`)

| Surface | Component | Before | After |
|---|---|---|---|
| Project coordinator (project page, both panes of the #3216 split) | `ConversationPane` → `ThreadComposer` | `+` → commands / Attach / Manage | unchanged (shared menu) |
| Thread: main column, right rail, floating window, split panes | `ThreadPanel` → `ThreadComposer` | `+` → commands / Attach / Manage | unchanged (shared menu) |
| Thread on a phone | `ThreadPanel` (`inlineRow`) | `+` → same menu, then settings icon | unchanged (shared menu) |
| Workspace home / Workdir new session | `NewSessionView` | **paperclip**, direct file picker, under the box | `+` → Attach files; disabled with reason without a folder / for a project |
| Standalone chat | `ChatPage` | none (no files, no commands) | none |
| Standalone Projects home | `HomePage` | none | none |

Main-app prompt fields (Image playground, prompt tools) are forms with their
own reference-image strip, not message composers, and are out of scope.
