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
- **Multi-line text:** Up acts only from the first line and Down only from
  the last line. Elsewhere they move the caret. A multi-line entry recalled
  by Up gets the caret at its start, so another Up keeps going. One recalled
  by Down gets the caret at its end.
- **Lines mean line breaks:** a long line that the box soft-wraps onto
  several rows counts as one line, so Up on any of its rows recalls history.
  The user chose this on 2026-12-09. A version that follows soft-wrapped rows,
  measured with a mirror of the textarea and checked in Chrome, is kept on the
  branch `tp/composer-history-softwrap-1f56ee` (commit 87102100e) in case the
  choice changes.
- **A steady box:** while Up/Down page through history the composer only
  grows. It keeps the stacked layout (input on its own row, + and send
  below) and the tallest height reached, so entries of different lengths do
  not make it jump on every key. Leaving history (the draft back, an edit, a
  send) lets it fit its text again. In the browser it changed size on 9 of
  10 keys before this, and twice after (2026-12-09).
- **Editing** a recalled entry ends browsing. The edited text becomes the
  new draft.
- **IME:** keys pressed while an IME is composing (`isComposing`, keyCode
  229) are never history keys.
- **Menus win:** the "/" menu's handler takes Up/Down before history sees
  them, and the "+" and send-mode menus hold focus. A recalled `/co…` does not
  open the "/" menu, so Up keeps browsing.
- **Suggestions:** `history.browsing` is true while a recalled entry sits
  unedited in the box. The next-prompt ghost text (#3076) hides while it is
  true, so Tab and → keep their usual meaning then. Down past the newest entry
  brings back an empty draft, and the ghost text with it.

## Sources

`entries` are what the host knows: in threads and the coordinator
conversation, the user's own web messages from the loaded events, newest
first, with their time (`components/project/conversation/inputHistory.ts`). Messages from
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
