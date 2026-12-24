# Images the agent reads

> Status: built (2026-12-24). User's request: when a session's agent looks at
> an image (Claude Code's Read on a `.png`, a screenshot tool), show the image.
> The call row alone does not say what it saw. User's decision: reuse what
> exists (uploads, the attachments route, the file tiles) rather than add a
> store or an endpoint.

## What Claude Code sends (probed, CLI 2.1.337)

Read on an image answers with a `tool_result` whose `content` is one image
block. It holds the picture **inline as base64**: the copy the model was shown,
already downscaled by Claude Code when large.

```json
{"type":"tool_result","tool_use_id":"toolu_…","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBOR…"}}]}
```

An MCP tool that returns image content (a browser screenshot) reaches the
model the same way, and has no file path at all. Before this change both were
dropped.

## Decision: keep the image from the result, as an upload

Serving the file the call named was rejected:

- a screenshot has no path;
- the file may have changed or gone since;
- it needs the project files guard, and `project_files` is off by default.

The image is kept from the result instead, and made an **upload of the
project**, the same kind of file a person attaches:

- **Parsing (agentboot).** The image blocks of a tool result become
  `transcript.Entry.Images`, for the live stream and for an imported session.
  Each carries the base name of the file the call named (`file_path`). Limits:
  ≤ 10 MiB per image, ≤ 8 per result.
- **Storing.** `entryEvent` stores each image with `WriteLibraryFile` as
  `uploads/<id>-<name>`. The event's payload lists them under `attachments`,
  as a message's are. The bytes never enter `thread_events` or the timeline.
  - **Name:** the file Read opened (`p99-before-after.png`), else
    `image.png` (`image-1.png`, `image-2.png`… for several).
  - **Id:** the first 12 hex digits of the image's sha256. The upload naming
    stays the same, so nothing that reads uploads changes. The same picture
    read again under the same name is the file already there, not a copy. The
    same picture under another name is a second file with the same id.
  - **Clash:** the id is 48 bits, and a file can be put there by hand. When
    the name is taken, the bytes are compared. If they differ, the existing
    file is kept and the image is saved with a random id (`SaveAttachment`).
  - Only png, jpeg, gif and webp are stored (what Claude is shown). An image
    that cannot be stored is left out and logged; its `[image]` mark stays in
    the output.
- **Serving.** Through the existing routes:
  - `threads/{id}/attachments/file` in a thread;
  - `library/file` in the coordinator's conversation.

  Remote hosts already forward both. There is no new route, and no change to
  the OpenAPI spec or the gateway's route table.

What comes with being an upload (accepted by the user):

- The images are listed in the Library under `uploads/`. They can be deleted
  there; the conversation then shows the tile as removed.
- They can be attached to the next message.
- They are not on the Files page, which lists what `send_file` sent.
- They are removed with the project's library.

## UI

- The call row shows its images under its line, open or not, with the host's
  attachment tiles (`AttachmentChips`). A folded run shows its calls' images
  under its summary, each picture once. Opening the run moves each image
  under its call.
- Click opens the conversation's preview. The images join its Left/Right with
  the sent files (`blockAttachments`). The ⋯ menu is the upload's: attach,
  show in Library, copy.

## Not done

- No cap on how many images a project keeps. Revisit if the Library fills up.
- Thumbnails load when their row (or folded run) renders. Thread pages that
  are not loaded yet fetch nothing; within loaded pages there is no
  viewport-based lazy loading.
