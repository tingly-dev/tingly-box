# Session message bookmarks

Proposed · [TEP-3323](https://github.com/tingly-dev/tingly-box/issues/3323)

## Save one message, return to it

Add a neutral outline/filled star beside Copy in `Transcript.tsx` → `MessageFooter` and independently on the question and answer of a completed `/btw` card. Label it **Bookmark message** / **Remove bookmark** (`aria-pressed`); reveal on hover or keyboard focus, keep saved stars visible and use the existing always-visible 44px phone actions. Roll back failed toggles. No composer row changes. Project stars still only promote projects; bookmarking never changes project order, conversation activity or unread state.

Put **Bookmarks** (bookmark glyph) alongside IM above Projects and Workdirs in `ProjectsSidebar` and the mobile drawer. Use the shared page and divided list rows, newest saved first. Show a short plain-text excerpt, Instruction / AI reply, `/btw` if applicable, save time and current project/thread or Workdir/session plus remote host. The row links to the source; the trailing star is a separate button. Preserve list position on Back. Empty state: “Use the star beside a message to find it here.”

## Two sources, two retention rules

- **Transcript:** `projects/internal/db/models.go` stores `ThreadEvent` in `thread_events`. `ProjectPage` uses `useTranscript(mainThreadId)` via `ConversationPane`; `OpenThreadPanel` and `WorkdirPage` use the thread feed and `ThreadPanel` (Workdir session ID = thread ID). `threadTranscript.ts` assigns event IDs to entries; `model.ts` retains the message in each block. Save only `(thread_id, event_id)` and save time for persisted top-level human instructions and assistant text, including standalone reports. Exclude system injections, files, tools, drafts and transient streams. A repeated report folds into the preceding assistant; use the surviving assistant ID and resolve report aliases across page boundaries (check the preceding event). Derive excerpts from the same display text, not raw payloads, attachment data or hidden citations.
- **Side question:** [session commands §3](../projects/.design/session-commands.md) intentionally keeps `POST /threads/{id}/btw` → `SideQuestion` out of the queue and event log. `Composer.tsx` holds the result in memory; closing it discards it, not merely collapses it. There is **no original event to link to**. Issue a random exchange ID on success. Only on explicit save retain the selected side once, keyed by `(thread_id, exchange_id, question|answer)`, with original time and optional nearest persisted event ID at ask time. Disclose “Saves this side message on this host until removed.” Bind each side to the response with a server-authenticated receipt over thread, ID, side, time, anchor and text; verify on save, never trust client attribution. No other half, prompt context, IM history import, agent replay or retroactive recovery. Unstar deletes that side.

## Scope and access

Recommend the source machine's Projects workspace, shared across its authorized Web UI clients, **not private per browser**. Confirm this sharing boundary before implementation, especially for `/btw`. Use a dedicated indexed bookmark collection because this is a cross-thread chronological feed with independent deletion, not a short thread setting. Unique target keys, idempotent PUT/DELETE, cursor by save time and ID; batch-resolve only the visible page and load saved IDs per open thread. Never embed side text in thread lists, logs, URLs or persistent browser caches.

Require Web UI authorization and current source access for every list, write and jump; validate thread membership and kind server-side. No new IM, agent or public-share access. Omit revoked sources and evict cached excerpts. Delete bookmarks with destroyed sources; for a stale link say “Message unavailable” without revealing metadata. Keep readable archives read-only without reopening work.

Use [D14](remote-hosts.md) prefixed entity IDs in routes and cache keys, native IDs only at rest. Register gateway routes and ID classifications. Merge paged local and connected-host lists (`onHost(host)` for entity-free reads), enforcing chosen-project visibility at the gateway **before** returning excerpts. Never forward an unrestricted remote list. Offline or older hosts get a retry/upgrade notice, not local fallback or removal.

## Jump contract

Resolve the current parent, not a saved URL. Use the project main route or `?thread=…`, or `paths.folder` + `groupHref` with host, path, group and `session`; add an opaque bookmark ID. Only the matching pane consumes it. Pause follow-tail before loading. Extend `useTranscript.locate` beyond tool calls: await the initial tail, then, if absent, use `PageThreadEvents` with inclusive `from=event_id` and exclusive `before=firstLoadedId`, prepend and deduplicate. This range ignores `limit`; for very long gaps prefer a bounded target window with earlier/later paging and explicit return to latest, never merge disjoint windows as contiguous.

After folding, expand clamped content, await the target row by event ID (not `data-block` index), center it inside the transcript, focus and briefly outline it in neutral ink. Cancel stale jumps on navigation. For `/btw`, locate the anchor if available, reopen the existing card read-only even after dismissal or refresh, expand and focus the selected side. If the anchor is gone, still open the saved side in its session. Preserve drafts and active side requests; never resend. Back returns to the list.

## Implementation order and checks

1. Projects store, service, thread handlers and gateway; regenerate both OpenAPI documents and client. Test duplicate saves, concurrent toggles, ordering, source deletion, access loss, forged receipts, host collisions and zero persistence for unstarred `/btw` exchanges.
2. Wire shared actions and saved state, then lazy Bookmarks routes in standalone and embedded shells. Cover failure rollback, stale/offline hosts, empty lists, localization, keyboard and touch.
3. Add deep-link resolution and browser tests: main, child and same-path Workdir groups; identical text, folded reports, old pages while streaming, dismissed `/btw` after reload, each side independently, missing targets and Back on desktop and phone. Update the copy and session-command ADRs when implemented.
