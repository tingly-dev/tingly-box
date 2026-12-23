# Next-prompt suggestions

After a turn, the composer offers the prompt the user is likely to type next, e.g. "run the tests" or "commit this". Research: `.research/next-prompt-suggestions.md`.

## Decisions (2026-12-09, user)

- **Pass-through.** We pass Claude Code's own suggestion through. We do not generate our own: `projects` calls no model directly, and Claude Code's version reuses the turn's warm prompt cache.
- **Off by default.** A per-project switch in Settings → Automation, "Suggest the next prompt" (`projects.prompt_suggestions`). Each suggestion costs one more short model request per turn.
- **Scope.** The coordinator and threads both get it. IM does not, for now.

## Wiring

1. **Launch.** `ExecutionOptions.PromptSuggestions` comes from the project: threads in `turnLaunch`, the coordinator in `launchOptions`. The Claude driver adds `--prompt-suggestions` only when the output is stream-json and the binary's `--help` lists the flag.
   - The probe runs once per binary build (path, size, mtime), so an auto-updated CLI is asked again.
   - An older CLI would refuse the unknown flag and the thread would not start, which is why the flag is never passed unchecked.
   - The flag is part of the launch signature, so switching it restarts the resident process at the next turn, which then resumes the session.
2. **Stream.** Claude Code writes `{"type":"prompt_suggestion","suggestion":…}` a moment after the turn's `result`, while the session is idle. That is not a turn start (only `system/init` is), so no unsolicited turn is opened. The accumulator turns the line into `PromptSuggestionMessage`, and the engine turns it into an entry of kind `KindPromptSuggestion`.
3. **Right turn.** A suggestion can arrive after the host has already sent the next message: Claude Code wrote it before reading that message. The engine drops any suggestion its resident Conductor reads while a turn is in flight (`Conductor.InTurn`, checked in event order). `RunTurn` marks the turn as in flight before it sends, so a stale suggestion is always read inside the next turn and dropped. A one-shot process has only one turn, so its suggestion always belongs to that turn.
4. **Projects.** `nextPrompts` holds one suggestion per thread, in memory only. It is never written to the transcript.
   - A suggestion is published as the hub event `next_prompt` `{thread_id, text}`. This event goes to the project's own stream, not the all-projects stream.
   - It is taken back (empty `text`) when the thread's next turn starts: `threadStore.SetRunning`, or the coordinator's `turnBegins`.
   - A suggestion is dropped if the project's switch is now off, because a process launched before the switch went off may still write one.
   - On the coordinator, it is shown only after a turn that took up the user's own message. After a thread's report or a check-in, a prediction of "what the user types next" answers nobody.
5. **Composer.** The `suggestion` prop on `Composer` comes from `ProjectPage` (the `next_prompt` events) through `ConversationPane` and `ThreadPanel`.
   - **Desktop:** ghost text (the placeholder) plus a `Tab` key hint. Tab or → puts the suggestion in the box. Enter on the empty box sends nothing.
   - **Touch:** a chip above the input; tapping it fills the box.
   - **When it hides:** once anything is typed or attached, while a turn runs, while the "/" listbox, the "+" menu or the /btw card is open, and while the composer is disabled. Tab and → are captured only while the ghost text shows.
   - **Input history:** the input-history branch adds a fourth condition, that no recalled entry is being browsed. Whichever of the two PRs lands second adds that check (`.design/composer-input-history.md` there).

## Not done (phase 2, a separate decision)

- Pausing generation when nobody has the project open (`set_prompt_suggestions_paused`, an `@internal` control request).
- Counting accepted vs ignored suggestions.
- IM quick-reply buttons.
- Restoring a suggestion after a page reload. Today the page has one only from the events it saw while open.
