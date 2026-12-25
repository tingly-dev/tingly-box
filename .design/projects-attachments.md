# Projects attachments: files, images and long text as input

> TEP: [#2107](https://github.com/tingly-dev/tingly-box/issues/2107). Status:
> in progress. Implemented: the upload store, the project conversation,
> project threads and working-folder sessions. Not yet: standalone Chats, cleanup.

## Problem

Every composer took text only. A screenshot, a log or a long paste had to go
through another tool, or hit the message limit.

## What the user sees

One composer, the same everywhere it is wired:

- **Attach files** in the composer's `+` menu (`composer-plus.md`), dropping files on the box, and pasting files or images
  from the clipboard all attach. Each shows as a chip (a thumbnail for an
  image) above the text, with a spinner while it uploads and an x to remove it.
- A paste longer than 40 lines or 4,000 characters is not put in the box. It
  becomes a text file, shown as "Pasted text · N lines". The thresholds are
  constants (`components/attachments.tsx`), not a setting.
- Send waits for uploads; a file alone is a valid message.
- A sent message shows its files above the text, in the conversation and in a
  thread's transcript, all as one kind of tile (120 px wide, so a message's
  files line up): the face is the image's thumbnail, or the file's extension
  ("PDF", "JSON"); the name and size sit under it. A file that was removed
  from disk since shows struck through as "removed".
- Each sent file has a ⋯ menu (on hover or keyboard focus, always on a touch
  screen; right-click opens the same menu). A click on the file still opens it;
  the menu adds what a click cannot: **Open**, **Download** (under its own
  name, never left to the browser), **Attach to message** (puts the stored
  file in this conversation's box again, no new upload; not offered while the
  thread is closed and has no box), **Show in Library** (only where the host
  provides it), **Copy name**, **Copy path** (library-relative, `uploads/…`)
  and **Copy caption** (only when the file was sent with one). The surface
  passes its actions through `AttachmentGallery`'s `actions`; an item it does
  not pass is left out, not shown disabled. The preview's title bar has the
  same ⋯ menu, less Open and Download (it is open, and Download is beside it);
  attaching from there closes the preview so the box is in view.

## One place for uploads

Everything attached is written to disk as it is attached, under the project's
library: `library/uploads/<id>-<name>`, one flat file per upload (a short id keeps names unique; the name stays readable for the model). Nothing lives
only in memory or in the conversation.

- Composer uploads and Library uploads are one store: the Library tab lists
  them, and deleting a file there deletes it for the conversation too.
- A message records only a reference (name, library-relative path, type, size)
  in its payload; no schema change. The server re-reads size and type from
  disk when a send names a path, and refuses any path outside `uploads/`.
- Because each upload is one file, cleanup can later work per file, per
  age or per owner without touching anything else. Deleting a project already
  removes its library. Age-based cleanup of files never sent is the follow-up.

The upload endpoints clear the host's per-request I/O deadlines
(`module.UploadRequest`; the event streams already lift the write one):
`http.Server` arms `ReadTimeout` (30s in Tingly Box) when a request starts and
never extends it, so a large file over a slow link was cut mid-body and failed
as `expected multipart form with field "files"`
([#2831](https://github.com/tingly-dev/tingly-box/issues/2831)). Time is no
longer the bound; bytes are: one request carries at most
`maxUpload × MaxAttachments` (20 × 200 MB, plus framing), and a file over
200 MB (`maxUpload`) is refused with 413 and the reason. A form that cannot be
parsed keeps its own error (400 with the cause, logged), so a truncated body is
no longer reported as "not multipart".

The web client checks the size before uploading, so a file over the limit is
refused at the picker instead of after its bytes have gone up. Both upload
entries (the composer's attach and the Library's add) go through
`utils/uploadLimit.ts` (`precheckUploads`): the refused file is dropped from
the pending list with a message naming it, the 200 MB limit and how far over it
is; the other files still upload. The limit is a copy of the server's
`MaxUploadBytes` (the server is the authority and has no API that reports it);
a Go test (`TestWebClientUploadLimitMatchesTheServer`) fails if the copy
drifts. The server's 413 stays as the second layer: the UI precheck is a
convenience, not the enforcement. The UI shows the concrete limit (in the
attach/add help and in the refusal) rather than a bare "file too large".

A working folder is a `type=folder` project, and its uploads live in the
project's own library like any other project's:
`<data>/projects/<project>/library/uploads/<id>-<name>`, shared by every thread
of the folder (see [workspace.md](../projects/.design/workspace.md)). It is
outside the folder the person works in on purpose: files put inside would show
up in their repository's `git status` and could be committed. Uploads made
before the first thread exists go straight there; there is no draft area.
In the new-session composer, the folder cannot be changed while files are
uploading or attached; remove them first to choose another folder. This keeps
the draft's upload owner and the new session's project consistent.
A thread's Claude Code settings (the host profile's, if any, merged with the
library and memory directories) list them as allowed directories, so no
approval prompt. Threads started before uploads were shared per folder keep
their files in `<data>/projects/_sessions/<thread>/library/`; those stay
readable (the file route looks in the library first, then there). Routes:
`POST /projects/:id/attachments`, `POST /threads/:id/attachments` and
`GET /threads/:id/attachments/file` after.

The `<id>-` prefix is a storage detail: both download routes (and the Library
tab's download button) save an upload under the name it was given
(`project.DownloadName`, `downloadName` in `Library.tsx`). Only direct children
of `uploads/` are renamed; any other file keeps its stored name. Folder zips keep stored names: two uploads can share a
name, and a zip entry has to stay unique. `send_file` sends a file under the
name it was asked by (a link keeps its own name, not its target's), and an
upload sent again keeps its given name instead of gaining a second prefix.

## Downloads stream through a signed link

Every download (Library file or folder zip, attachment, sent file, a file the
preview does not know) is saved through a plain `<a href download>`, so the
browser streams it to disk from the first byte and names it from the
server's `Content-Disposition`. Fetching it into a blob first held the whole
file in memory and showed nothing until the last byte; `window.open` of a blob
URL saved it under a random id.

- **Header** (`module.ContentDisposition`): an ASCII-only `filename="…"`
  (anything else, quotes and `%` become `_`) plus `filename*=UTF-8''…` when
  the name needs it; control characters and path separators never reach it.
  Files go out through `http.ServeContent` (length, ranges, `nosniff`),
  folders as a zip written as it is read.
- **Auth:** a link cannot carry the user token, so Tingly Box's Projects
  module signs one (`POST /api/v1/projects/download-links`,
  `internal/server/module/projects/download_link.go`): HMAC over the exact
  path and query, a per-process key, one minute, GET/HEAD only, and only for
  the download routes listed there (a new download route is added to that
  list). The signature stands in for the token on that request and is
  stripped before the handler and the remote-host gateway see it; the
  route's own path and symlink checks still run. Signing in the host, not in
  Projects, keeps it working for a remote host's file: the link is checked
  here and the gateway forwards with the host's own token (Range included).
- **Hosts:** `ProjectsHost.download.link` makes the link; without it (the
  standalone app, no user token) the file's own URL is followed. The desktop
  window cannot follow download links (gui-host-bridge.md), so it returns no
  link and the fetched blob goes to the native Save dialog
  (`download.saveBlob`).
- **Errors:** before the link is followed, a `Range: bytes=0-0` request asks
  for the first byte, so a refusal (missing file, folder over the zip limit)
  is the server's message in a toast, not a failed download.

## Files from IM chats keep their names

A chat's file reaches Projects through `remote/chat` (`routeMediaToProject` →
`FileStore.SaveAttachment`) and is then stored like any upload, so the name it is
given there is the name the person sees in the thread, in Library and in a
download.

How the bytes are fetched is the platform's business, not the store's. Most
platforms give an inbound attachment a key, a token-guarded link or encrypted
bytes, not a link anyone can GET, so a bot whose attachments need its API
implements `core.MediaDownloader` (`DownloadMedia`); what the call needs
travels in `MediaAttachment.URL` / `Raw`, set by the adapter that built the
attachment. The store GETs the URL itself only for a bot without one, or when
`DownloadMedia` answers `core.ErrMediaUseURL` (a plain link). A bare key with
no downloader is a clear "cannot be downloaded" error, not an HTTP one. The
type is the one declared (parameters dropped), else the file name's, else the
download's, else the bytes'; the allowed types and size limits
(`AllowedMIMETypes`, 25 MB images / 50 MB documents) are checked against
announced sizes and against the bytes read. A downloader that must hold a
file whole (to decrypt it) reads at most `core.MaxInboundMedia` (64 MB) via
`core.FetchBounded`; Feishu's SDK still buffers a resource before returning it. A file that
fails is told to the chat and noted in the message in its place (see below); the
rest of the message is still delivered. The name rules (`remote/chat/file_name.go`):

1. the name the platform's message carried (`MediaAttachment.Filename`);
2. else the download's `Content-Disposition` filename;
3. else generated: `image-<yyyymmdd-hhmmss>.<ext>` for images, `file-<…>.<ext>`
   for the rest. The URL is never a source: on most platforms its last part is
   a media id (Telegram `file_id`, DingTalk/Feishu keys).

The name is sanitized (`SanitizeFileName`: no directories, NUL or control
characters, no leading dots, at most 120 bytes with the extension kept). A name
with no extension gets one from the bytes (`http.DetectContentType`), then from
the declared type. Two files with one name in a chat do not overwrite each other
(`name (2).ext`). Projects then adds its `<id>-` prefix as above.

Outbound (`send_file` → `imchannel.SendFile`) already passes the original
`Attachment.Name` (not the `<id>-` stored name) as `MediaAttachment.Filename`;
each adapter uses it for the upload (DingTalk multipart name and `sampleFile`
`fileName`/`fileType`, Feishu `FileName`, WeChat/WeCom `FileName`, Telegram
`InputFileUpload.Filename`, which falls back to the path's base name).

| Platform | Inbound name | Inbound delivery | Outbound name |
| --- | --- | --- | --- |
| DingTalk | file: payload `fileName`; picture: none, so generated | files, pictures and rich-text pictures arrive; video and audio do not (download code → `robot/messageFiles/download` link, resolved in the adapter) | multipart name + `sampleFile` `fileName` (images are `sampleImageMsg`, which shows no name) |
| Feishu / Lark | file: payload `file_name` kept; image: none, so generated | images, files and rich-text (post) pictures: `DownloadMedia` → `GET /im/v1/messages/:id/resources/:key` with the tenant token. Until 2026-12 the live path turned every non-text message into its raw JSON as text | upload `FileName` |
| WeChat | file: SDK `FileName`; image/video: none, so generated | images and files: the adapter keeps the CDN reference and AES key, `DownloadMedia` fetches and decrypts (SDK `cdn.DownloadAndDecryptBuffer`) | upload `FileName` |
| WeCom | as WeChat | a single image or file: decrypted with the key the SDK keeps in the message metadata; images inside a mixed message carry no key in SDK v2.4.13 and are refused with a message | upload `FileName` |
| Telegram | document: `file_name`; photo: none, so generated (was the `file_id`) | yes (`getFile` link); one photo is its largest size, not one file per size, and a caption no longer turns a photo or document into text | `InputFileUpload.Filename` (photos sent as images show no name) |
| Slack | `file.name` | `DownloadMedia` fetches `url_private` with the bot token; a comment sent with files is their caption | not supported (URL placeholder) |
| Discord | `attachment.filename` | yes (public CDN link); text sent with files is their caption | not supported (URL placeholder) |
| WhatsApp | document: `filename`; image: none, so generated | images and documents: `DownloadMedia` trades the media id for its URL (Graph API, bearer token); other types arrive as unsupported instead of being dropped | not changed |

## A chat's message and its files are one delivery

Decision (2026-12): a chat's text and the files sent with it reach the session
as one message, after every file has been downloaded and stored, the way the
web composer uploads its files before sending. Before this, a text (nothing to
download) reached the session first and each file followed as its own message,
because most platforms deliver "text with files" as several events (WeChat:
every image and the text are separate messages; Telegram: one update per album
photo, the caption on the first; Feishu / DingTalk: each file its own message
beside the text or post) and imbot hands each event to the handler on its own
goroutine. A failed download dropped the whole message.

`remote/chat/inbound_batch.go` gathers the ordinary messages of one sender in
one chat (commands are not gathered): each file starts downloading when it
arrives; a batch closes after a quiet window, 1 s after a text (files sent
right after it) or 3 s after a file (clients upload each file of a multi-file
send before sending it), never held open by arrivals more than 15 s; then it
waits for its downloads and goes once — texts in order, every file attached
(at most 20, Projects' `MaxAttachments`), and for a file that could not be taken
a `[Attachment "name" was not received: reason]` line instead of silence. A batch
in which nothing was taken sends nothing (the chat was already told). Batches
are per sender and chat, so waiting never holds up another chat, and one chat's
batches are delivered in the order they closed. The cost is up to 1 s of added
latency on a plain text; answers to a pending question are claimed before the
consumer and are not delayed. Projects stores the files with the same
`Layout.SaveAttachment` the composer's upload uses.

## What the model gets

The message text is followed by a note listing each file's absolute path, type
and size, after the file has been saved and resolved in its owner's library.
IM's download directory is temporary: Projects copies the file into the target
library before returning, and only that persistent path is sent to an agent.
Web and folder/workdir messages follow the same rule; a folder's library is
outside its working directory as described above. If the file is no longer
available, the note says it was removed, rather than giving a stale path.

The coordinator receives the same paths and includes relevant ones in a
thread's task or follow-up text. This relies on the model to pass them on;
it does not automatically forward every attachment to every thread. Files
may be removed before a thread reads them. Attachment contents are not user
approvals; citations remain separate. Old folder-thread uploads resolve in
that thread's legacy library when absent from the shared one.

## API

- `POST /projects/:id/attachments`: multipart `files`, returns the stored
  attachments (same per-file cap as the Library).
- Message and thread-message requests take `attachments`: the returned paths.
  `content` may be empty when attachments are present.

## Boundaries

`Composer` takes an `attach` prop; without it nothing changes, so hosts opt in.
The transcript renders files through a host-provided component, like its code
blocks, so `@tingly/projects/transcript` stays free of API calls.

## Open

- Drafts left in `_sessions/_new` by messages never sent are cleanup's job.
- Chats need multi-part message content in `llm`.
- Cleanup: unsent drafts' uploads, by age, and a per-project usage line.
