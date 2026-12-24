# Session message bookmarks

Accepted · [TEP-3323](https://github.com/tingly-dev/tingly-box/issues/3323)

## Save one message, return to it

Add a neutral outline/filled star beside Copy in `Transcript.tsx` → `MessageFooter` and independently on the question and answer of a completed `/btw` card. Label it **Bookmark message** / **Remove bookmark** (`aria-pressed`); reveal on hover or keyboard focus, keep saved stars visible and use the existing always-visible 44px phone actions. Roll back failed toggles. No composer row changes. Project stars still only promote projects; bookmarking never changes project order, conversation activity or unread state.

## Discovery: project first, workspace on demand

Use Tabler `IconBook` (`ti-book`) for the Projects and Workdirs group headers, matching the other header actions. Keep stars for individual messages.

- **Projects group header:** book icon before Settings and Add, not another sidebar item. Open a dialog (full-screen on phones). Default to the open project or Workdir group, otherwise All bookmarks. A single scope selector switches between these and other accessible projects or groups, distinguishing remote hosts. Re-evaluate on each open; never persist the filter as a workspace preference.
- **Workdirs group header:** the same dialog, limited to local Workdirs. Start on the active folder group, otherwise All workdirs. Groups are distinguished by ID, not just path.
- **Remote hosts:** no host-level bookmark menu. Open a subscribed remote project or Workdir from the Projects selector, or use the remote project’s Overview tab. Direct remote bookmark reads require a chosen project.
- **Project Overview → Bookmarks:** a tab beside Threads and Library, scoped permanently to this project. Include both the coordinator conversation and every thread. No separate thread index, project-title shortcut or dedicated bookmarks route. The project star still controls project ordering only.
- **One list, one action:** all Projects sessions (coordinator, thread and Workdir) use the same message stars, including `/btw`. All entry points share the same newest-first list, with role, excerpt, save time and source. The row opens the original; the trailing star removes the shared bookmark without navigating. Close any covering drawer or dialog on jump. Changing filters never shows the previous scope's excerpts.

## One event model, two kinds of history

- **Transcript:** `projects/internal/db/models.go` stores `ThreadEvent` in `thread_events`. `ProjectPage` uses `useTranscript(mainThreadId)` via `ConversationPane`; `OpenThreadPanel` and `WorkdirPage` use the thread feed and `ThreadPanel` (Workdir session ID = thread ID). `threadTranscript.ts` assigns event IDs to entries; `model.ts` retains the message in each block. Set `thread_events.starred_at` on persisted top-level human instructions and assistant text, including standalone reports, and on files (see File bookmarks). Exclude system injections, tools, drafts and transient streams. A repeated report folds into the preceding assistant; use the surviving assistant ID for new saves and retain folded report IDs for jumping to and removing bookmarks created before the preceding page loaded. Derive excerpts from the same display text, not raw payloads, attachment data or hidden citations.
- **Side question:** [session commands §3](../projects/.design/session-commands.md) stores every successful Web or IM `/btw` exchange on the source host. Write `btw_user` and `btw_assistant` together with distinct event IDs and a shared request ID. Neither side enters the queue, transcript, incremental feed, session replay, fork or activity counts. Closing the card only dismisses it. Each half can be starred independently; removing a star never deletes the event.
- **Storage:** no new table. A partial index on non-null `starred_at` serves the list. PUT/DELETE use the event ID only, preserve `updated_at` and never accept message text. Forked copies start unstarred. Workspaces that ran the preview import existing bookmarks once, retaining the legacy table as an unused backup. Older builds do not filter side-event kinds: upgrade the source host before use and avoid downgrading a populated database.

## Scope and access

Bookmarks belong to the source machine’s Projects workspace, **shared by its authorized Web UI clients**, not private per browser. This includes explicitly saved `/btw` sides. One joined query resolves current visible excerpts, ordered by save time and ID. A thread-scoped read also returns its saved side text. Refresh on writes, navigation and window focus. Never embed side text in thread lists, logs, URLs or persistent browser caches.

Require Web UI authorization and current source access for every list, write and jump; validate thread membership and kind server-side. No new IM, agent or public-share access. Omit revoked sources and evict cached excerpts. Delete bookmarks with destroyed sources; for a stale link say “Message unavailable” without revealing metadata. Keep readable archives read-only without reopening work.

Use [D14](remote-hosts.md) prefixed entity IDs in routes and cache keys, native IDs only at rest. Register gateway routes and ID classifications. Merge local and connected-host lists (`onHost(host)` for entity-free reads), enforcing chosen-project visibility at the gateway **before** returning excerpts. Never forward an unrestricted remote list. Offline or older hosts get a partial-results notice and retry, not local fallback or removal.

## Jump contract

Resolve the current parent, not a saved URL. Use the project main route or `?thread=…`, or `paths.folder` + `groupHref` with host, path, group and `session`; add an opaque bookmark ID. Only the matching pane consumes it. Each visit, even to the same URL, resets the jump or dismissed side card without remounting the conversation or draft. Pause follow-tail before loading. Extend `useTranscript.locate` beyond tool calls: await the initial tail, then, if absent, use `PageThreadEvents` with inclusive `from=event_id` and exclusive `before=firstLoadedId`, prepend and deduplicate. This range ignores `limit`; very long gaps can therefore be expensive.

After folding, expand clamped content, await the target row by event ID (not `data-block` index), center it inside the transcript, focus and briefly outline it in neutral ink. Cancel stale jumps on navigation. For `/btw`, open a focused read-only card with the selected side in the source session even after dismissal or refresh; no timeline position exists. Preserve drafts and active side requests; never resend. The docked tab stays selected while viewing a message.

## File bookmarks

Decided. Files the agent sends (`send_file`) and files a person attaches (composer or IM) can be bookmarked. A file bookmark is the bookmark of the event the file belongs to, so it always jumps back to that message or sent-file card.

**Where files live.** There is no file table: every file is an event's `payload.attachments`, so each file already has a stable event ID.

- `send_file` writes a `file` event (caption = `content`, one attachment) on the sending thread. The tool call row is hidden in the transcript; the file card is its visible result and the jump target. A project thread's file also gets a coordinator copy (`source = thread`, `source_ref` = sending thread, same payload).
- Composer and IM uploads are written into the `user` event that carries them when the message is sent, up to 20 per event; IM files arrive in the same event as their text. An upload never sent has no event.
- Library uploads and unsent outputs have no event and nothing to jump to: not bookmarkable.

**Decisions.**

- **Star the carrying event.** Reuse `starred_at`; no new column, table or route. `bookmarkEvent` also admits top-level `file` events the session sent itself (with or without a caption) and person-written `user` events that carry attachments but no text. A sent file is exactly one file; a person's message with several files is one bookmark, the same star as its footer's.
- **One bookmark per file.** Starring a coordinator's copy saves the sending thread's original (same `source_ref` thread and payload), so the Files page, the thread and the conversation agree, and the bookmark jumps to the thread. A thread-scoped read returns such a bookmark with `copy_id`, so the copy shows as saved where it is read; `copy_id` is a D14 entity ID.
- **Bound to the event, not the disk.** The list returns the event's attachments (`files`) as recorded and does no file lookups. If the file is gone from the library, the bookmark is unaffected; opening it behaves as any chip does. Deleting the thread or project removes the bookmark with its events; forked events start unstarred.
- **Jump:** the existing contract. Each sent-file chip carries its event's `data-message-id`, because consecutive sent files render as one row.
- **Remote hosts:** same routes and gateway checks as messages; only the response grew (`files`, `copy_id`).
- **UI, all reused:** the sent-file chip's ⋯ menu (`AttachmentMenu`) has **Bookmark file** / **Remove bookmark**, and a saved chip keeps a small neutral star mark. A person's message keeps its footer star, now also when it carries only files; its chips have no star of their own. The Files page row has `BookmarkButton` before Download (state from the project's bookmarks, keyed by `event_id`). `BookmarkList` (bookmarks dialog and Overview tab) has a kind `Select` (All / Messages / Files) beside the scope; Files are rows with files, Messages everything but sent files. File rows show the Files-page thumbnail, the names, the caption or message text and the source line.

**Rejected:** per-file stars in a JSON column on the event (exact for one upload out of many, but a migration, a heavier list query and a second star on one message); a Files-page pin by library path in `projects.config_json` (only sent files, content in a settings field, no event link).
