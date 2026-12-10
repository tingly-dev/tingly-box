# Sent files lists

The files threads publish with `send_file` are listed in two places:

- **Thread:** a Files card in the thread's details rail.
- **Project:** a Files button in the project's top bar, which opens a dialog
  with every file in the project.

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

`components/project/PublishedFiles.tsx` holds `PublishedFilesList`,
`usePublishedFiles` and `ProjectFilesDialog`.

- **Rows:** an image thumbnail (loaded with auth through `useStoredFile`),
  the name, the caption, then sender · time · size. Clicking a row previews
  anything the library previews, with Left/Right stepping through images; any
  other file opens in the browser. Each row also has download and
  "show in conversation" buttons.
- **Long lists:** search covers name, caption and sender. It is always on in
  the dialog, and in the rail once there are more than 8 files. The dialog
  also has a thread filter. Rows render 50 at a time. The rail card shows the
  latest 5 and a "show all".
- **Show in conversation:** every attachment chip carries
  `data-attachment-path`. `ThreadPanel` / `ConversationPane` find the chip,
  scroll to it and mark it. If it isn't found they read earlier pages
  (`onLoadEarlier`), and they wait briefly for a thread that has just opened
  to render. From the project dialog, a thread's file opens that thread; the
  coordinator's opens the conversation.
- **Refreshing:** the thread's list is read again when a new file event
  arrives. The project dialog reads again each time it opens.
