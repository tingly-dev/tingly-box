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

- **Transcript:** `projects/internal/db/models.go` stores `ThreadEvent` in `thread_events`. `ProjectPage` uses `useTranscript(mainThreadId)` via `ConversationPane`; `OpenThreadPanel` and `WorkdirPage` use the thread feed and `ThreadPanel` (Workdir session ID = thread ID). `threadTranscript.ts` assigns event IDs to entries; `model.ts` retains the message in each block. Set `thread_events.starred_at` on persisted top-level human instructions and assistant text, including standalone reports. Exclude system injections, files, tools, drafts and transient streams. A repeated report folds into the preceding assistant; use the surviving assistant ID for new saves and retain folded report IDs for jumping to and removing bookmarks created before the preceding page loaded. Derive excerpts from the same display text, not raw payloads, attachment data or hidden citations.
- **Side question:** [session commands §3](../projects/.design/session-commands.md) stores every successful Web or IM `/btw` exchange on the source host. Write `btw_user` and `btw_assistant` together with distinct event IDs and a shared request ID. Neither side enters the queue, transcript, incremental feed, session replay, fork or activity counts. Closing the card only dismisses it. Each half can be starred independently; removing a star never deletes the event.
- **Storage:** no new table. A partial index on non-null `starred_at` serves the list. PUT/DELETE use the event ID only, preserve `updated_at` and never accept message text. Forked copies start unstarred. Workspaces that ran the preview import existing bookmarks once, retaining the legacy table as an unused backup. Older builds do not filter side-event kinds: upgrade the source host before use and avoid downgrading a populated database.

## Scope and access

Bookmarks belong to the source machine’s Projects workspace, **shared by its authorized Web UI clients**, not private per browser. This includes explicitly saved `/btw` sides. One joined query resolves current visible excerpts, ordered by save time and ID. A thread-scoped read also returns its saved side text. Refresh on writes, navigation and window focus. Never embed side text in thread lists, logs, URLs or persistent browser caches.

Require Web UI authorization and current source access for every list, write and jump; validate thread membership and kind server-side. No new IM, agent or public-share access. Omit revoked sources and evict cached excerpts. Delete bookmarks with destroyed sources; for a stale link say “Message unavailable” without revealing metadata. Keep readable archives read-only without reopening work.

Use [D14](remote-hosts.md) prefixed entity IDs in routes and cache keys, native IDs only at rest. Register gateway routes and ID classifications. Merge local and connected-host lists (`onHost(host)` for entity-free reads), enforcing chosen-project visibility at the gateway **before** returning excerpts. Never forward an unrestricted remote list. Offline or older hosts get a partial-results notice and retry, not local fallback or removal.

## Jump contract

Resolve the current parent, not a saved URL. Use the project main route or `?thread=…`, or `paths.folder` + `groupHref` with host, path, group and `session`; add an opaque bookmark ID. Only the matching pane consumes it. Each visit, even to the same URL, resets the jump or dismissed side card without remounting the conversation or draft. Pause follow-tail before loading. Extend `useTranscript.locate` beyond tool calls: await the initial tail, then, if absent, use `PageThreadEvents` with inclusive `from=event_id` and exclusive `before=firstLoadedId`, prepend and deduplicate. This range ignores `limit`; very long gaps can therefore be expensive.

After folding, expand clamped content, await the target row by event ID (not `data-block` index), center it inside the transcript, focus and briefly outline it in neutral ink. Cancel stale jumps on navigation. For `/btw`, open a focused read-only card with the selected side in the source session even after dismissal or refresh; no timeline position exists. Preserve drafts and active side requests; never resend. The docked tab stays selected while viewing a message.

## Proposed: file bookmarks

Proposed, not decided. Files the agent sends (`send_file`) and files a person attaches (composer or IM) can be bookmarked and jump back to where they arrived.

**How files are recorded today.** No file table: every file is an event's `payload.attachments` (library path `uploads/<id>-name`, unique per stored copy), so each file already has a stable event ID.

- `send_file`: `PublishFile` writes a `file` event (caption = `content`, exactly one attachment) on the sending thread. The tool call row itself is hidden in the transcript (`isSendFileRun`); the file event is its visible card and the right jump target. A project thread's file also gets a coordinator copy (`source = thread`, `source_ref` = sending thread, same payload, no pointer to the original event ID; the original is the sender's `file` event with the same path).
- Composer and IM: `SaveAttachment` stores the upload first; the `user` event that carries it is written when the message is sent (or released from held), up to 20 files per event. IM files arrive in the same event as their text. An upload that is never sent has no event.
- Library uploads and unsent outputs have no event and nothing to jump to: out of scope.
- Today `bookmarkEvent` excludes `file` events and attachment-only user messages (empty `content`).

**Recommended: star the carrying event (option A).** Reuse `starred_at`; a file bookmark is a bookmark whose event carries attachments.

- **Data:** no new column or route. Extend `bookmarkEvent` to top-level `file` events (with or without caption, own or `source = thread`) and to `user` events that carry attachments even without text. The list adds `files` (name, path, type, size, `missing`) read from the payload, with `missing` computed like the Files page. A `send_file` star is exactly one file; a person's message with several files is one bookmark that lists them, the same star as the message footer's.
- **Jump:** the existing contract with the event ID. Consecutive sent files render as one group with one `data-message-id`, so each sent-file chip carries its own event ID (or the reveal falls back to `data-attachment-path`, as "Show in conversation" does).
- **Coordinator copies:** a star belongs to the event clicked, so a copy starred in the conversation jumps back to the conversation; the Files page stars the sender's original. The Files filter shows one row per path (newest save).
- **Deleted file:** the bookmark stays and still jumps; the row is struck through with "File unavailable" and no download, like a missing Files-page row. A deleted thread or project removes it with its events, as for messages.
- **Fork:** forked events start unstarred (already true).
- **Remote hosts:** same routes, D14 IDs and gateway checks as messages; thumbnails load through the source host's `attachments/file` with the prefixed thread ID. Only the response shape grows, so regenerate `openapi.json`; the route and ID tables do not change.
- **UI, all reused:** sent-file chip ⋯ menu (`AttachmentMenu`, also in `PreviewMenu`) gets **Bookmark file** / **Remove bookmark**, and a starred chip keeps a small neutral star mark. A person's message keeps its footer star, now also shown when it carries only files; its chips get no star of their own. The Files page row gets `BookmarkButton` before download (the files API adds `starred`). The bookmarks dialog and the Overview Bookmarks tab add a second `Select` next to the scope (All / Messages / Files); file rows show the Files-page thumbnail, name, caption and the same source line.

**Alternatives:**

- (B) Per-file stars in a JSON column `thread_events.file_stars` (`{path: saved_at}`, partial index, one write method, `PUT …/bookmarks/:target?file=`). Exact for one file out of many on a person's message, but a migration, a `json_each` list query and a second star on the same message. Additive later if per-upload stars are wanted.
- (C) Pin from the Files page, kept by library path in `projects.config_json`. Rejected: covers only sent files, puts content in a settings field, and loses the event link (copies and forks share the path).

**Open:** whether starring a coordinator copy should save the sender's original instead (one bookmark per file; the jump then opens the thread, not the conversation).
