# Composer input history (Up/Down recall)

Every composer recalls the user's earlier messages with Up/Down, the way a
shell or Claude Code does. The behaviour lives in one primitive,
`useInputHistory` (`frontend/packages/ui/src/hooks/useInputHistory.ts`,
exported from `@tingly/ui`). The Projects `Composer` uses it, so the coordinator
conversation, threads, folder sessions, the Home box and the new-session box
all get it.

## Keys

- **Up** recalls the previous entry when the caret is on the box's first
  line, with no selection and no modifier. In an empty box that is always
  true.
- **Down** walks forward again. It only acts while an entry is recalled.
  Past the newest entry the draft from before browsing comes back.
- **Rows, as the user sees them:** Up acts only from the box's first row and
  Down only from its last row. Soft-wrapped rows count, not just line breaks.
  Elsewhere the keys move the caret one row, as usual. The caret's row is
  measured with a hidden copy of the textarea that wraps the same way: same
  font, padding and content width. The marker there holds the text after the
  caret, so at a wrap after a space it lands on the next row, where the caret
  shows. jsdom has no layout, so it falls back to line breaks only. The unit
  tests fake a layout, and the real wrapping was checked in Chrome.
- **Caret after a recall:** an entry recalled by Up that takes several rows
  gets the caret at its start, so another Up keeps going. A one-row entry, or
  one recalled by Down, gets the caret at its end.
- **Editing** a recalled entry ends browsing. The edited text becomes the
  new draft.
- **IME:** keys pressed while an IME is composing (`isComposing`, keyCode
  229) are never history keys.
- **Menus win:** the "/" menu's handler takes Up/Down before history sees
  them, and the "+" and send-mode menus hold focus. A recalled `/co…` does not
  open the "/" menu, so Up keeps browsing.
- **Suggestions:** `history.browsing` is true while a recalled entry sits
  unedited in the box. Ghost text and other suggestions shown in the box must
  hide while it is true.

## Sources

`entries` are what the host knows: in threads and the coordinator
conversation, the user's own web messages from the loaded events, newest
first, with their time (`components/project/inputHistory.ts`). Messages from
IM, the coordinator (`source: thread`) or the system, card answers
(`payload.answer`) and subagent prompts are excluded. The standalone chat
passes its user messages.

`storageKey` adds a small list in localStorage of what this box sent: each
send is recorded once the host accepts it, and a refused send is not. The list
survives a reload and covers messages outside the loaded window. Keys come from
`historyStorageKey(name)` (`tingly-project.history.<name>`): per thread
(`ThreadComposer`'s `draftKey`), `home`, and `newSession`. The standalone chat
does not store one, because its messages are loaded whole.

The two sources merge as follows: entries with a time are sorted newest
first, untimed entries follow in their given order, blanks are dropped, and
each text appears once (trimmed, at its newest occurrence). Both the offered
list and the stored list hold at most `limit` entries (50). Inputs longer
than 4000 characters are not stored.

## API

```ts
const history = useInputHistory({ value, onChange, entries, storageKey, limit, enabled });
// in onKeyDown, after any menu's own handling:
if (history.onKeyDown(e)) return;
// once a send is accepted:
history.record(sentText);
// hide ghost text while history.browsing
```
