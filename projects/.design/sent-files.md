# Sent files lists

The files threads publish with `send_file` are listed in two places:

- **Thread:** a Files card in the thread's details rail.
- **Project:** the Files page of the project settings (Work group, after
  GitHub), with every file in the project. The coordinator's `Files` pill opens
  the settings on it, like `Schedules` (the "⋯" menu has no copy of it); it is
  also reachable as `?settings=files` and from the phone's page list. It is
  not a page of the project defaults (the files belong to one project).
  Until 2026-12-23 this was a separate dialog; it moved so every project-level
  page opens one way, in one window.

## Data

`PublishFile` stores each file as a `file` event (`content` = caption,
`payload.attachments` = the stored copy under `uploads/`) on the sending
thread. For a project thread, it also adds a copy to the coordinator's
conversation with `source = thread`.

- `GET /threads/{id}/files` lists the thread's own `file` events, newest
  first. Copies (`source = thread`) are excluded, so the coordinator's list
  holds only the files it sent itself.
- `GET /projects/{id}/files` covers every thread of the project, each named
  by `thread_title` / `thread_seq`, with `main` marking the coordinator. Every
  file is listed once, under the thread that sent it.
- Each list is capped at 1000 (the newest). The query is
  `Store.ListPublishedFileEvents`.
- `missing` is set when the stored copy is gone from the library (for
  example, deleted in the Library tab). The entry stays listed, without a
  thumbnail or download.
- Downloads go through the sending thread's `attachments/file`, the same
  endpoint the conversation's chips use, so folder sessions' own upload
  areas keep working.

## UI

`components/project/library/PublishedFiles.tsx` holds `PublishedFilesList`,
`usePublishedFiles` and `ProjectFilesPanel` (the Files page's body;
`ProjectSettingsDialog`'s `FilesTab` hosts it).

- **Rows:** an image thumbnail (loaded with auth through `useStoredFile`),
  the name, the caption, then sender · time · size. Clicking a row previews
  anything the library previews, with Left/Right stepping through images; any
  other file opens in the browser. Each row also has download and
  "show in conversation" buttons.
- **Long lists:** search covers name, caption and sender. It is always on in
  the Files page, and in the rail once there are more than 8 files. The page
  also has a thread filter. Rows render 50 at a time. The rail card shows the
  latest 5 and a "show all".
- **Show in conversation:** every attachment chip carries
  `data-attachment-path`. `ThreadPanel` / `ConversationPane` find the chip,
  scroll to it and mark it. If it isn't found they read earlier pages
  (`onLoadEarlier`), and they wait briefly for a thread that has just opened
  to render. From the Files page, a thread's file closes the settings and opens that
  thread; the coordinator's opens the conversation.
- **Bookmark:** the Files page's rows have the message bookmark star, saving
  the file's event ([file bookmarks](../../.design/session-message-bookmarks.md#file-bookmarks)).
- **Refreshing:** the thread's list is read again when a new file event
  arrives. The Files page reads again each time it is opened.

## Sent once

A project thread's `send_file` reaches the user once: the relay posts it to the
chats bound to the thread and its ancestors (the project's chats included),
and the conversation gets a copy (`source = thread`). The coordinator used to
send the same file again: the report it read said only "I sent shot.png", the
rules asked it to pass on a finished thread's files, and it called `send_file`
on the path from the report. The chat got the file twice (seen in the field,
2026-12).

- **The report says what was sent.** A thread's report carries the files it
  sent since its last report (`Threads.sinceReport` + `sentFilesOf`, payload `files`, at
  most 20) as `<sent_file name path>caption</sent_file>` in the report's
  envelope; a held report's files join the follow-up's (`mergeSentFiles`). The
  system writes the element (`escapeEnvelope` knows `<sent_file`). The
  coordinator's rules say such a file is already in the conversation and the
  chats: name it, do not send it again unless the user asks.
- **`send_file` skips a repeat.** When the coordinator sends a file whose bytes
  equal a file a thread put in the conversation since the user's last message
  there (`Service.sentByThread`; system notes do not count as the user), it is
  not stored or delivered again: the tool returns the thread's copy's
  `message_id` and says it was not sent again. Once the user writes again (for
  example "send it again"), the same file goes out. A thread's own sends, and
  a different file with the same name, are never skipped.
