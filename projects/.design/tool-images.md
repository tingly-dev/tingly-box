# Images the agent reads

> Status: built (2026-12-24). User's request: when a session's agent looks at
> an image (Claude Code's Read on a `.png`, a screenshot tool), show the image;
> the call row alone does not say what it saw. These are not sent files: they
> stay off the Files page and out of the Library.

## What Claude Code sends (probed, CLI 2.1.337)

Read on an image answers with a `tool_result` whose `content` is one image
block holding the picture **inline as base64**, the copy the model was shown
(already downscaled by Claude Code when large):

```json
{"type":"tool_result","tool_use_id":"toolu_…","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBOR…"}}]}
```

The stream-json line also carries `tool_use_result.file` (the same base64,
plus `originalSize` and `dimensions`). An MCP tool that returns image content
(a browser screenshot) reaches the model the same way: image blocks in the
tool result, and no file path at all. Before this change both were dropped
and the result read as empty, or as `[image]` in an imported session.

## Decision: store the bytes from the result, not serve the path

| | Serve the file the call named | **Store the image from the result** (chosen) |
|---|---|---|
| Screenshot / MCP images | not covered (no path) | covered |
| File changed or deleted since | shows the wrong image, or nothing | shows what the agent saw |
| Security | needs the per-session allowed-dirs guard and `project_files` | serves only files Projects wrote, by hash name |
| Cost | none | disk, bounded below |

- **Where:** `<projects>/<project id>/tool-images/<sha256>.<ext>` (`Layout.ToolImagesDir`).
  Beside the library, not in it. Named by content: the same picture read
  twice is one file, and a file never changes (served `immutable`). It goes
  with the project's directory when the project is deleted.
- **Event:** the `tool_result` event keeps its text (`[image]` marks) and its
  payload gains `images: [{name, type, size, width, height}]`. The bytes
  never enter `thread_events` or the timeline.
- **Limits:** each image ≤ 10 MiB decoded, ≤ 8 per result
  (`transcript.MaxImageBytes` / `MaxImages`). Only png, jpeg, gif and webp
  are stored (the types Claude accepts). An image that cannot be stored is
  left out and logged; the row shows as before.
- **Route:** `GET /api/v1/projects/{id}/tool-images/{name}`. Only names of the
  form `<64 hex>.<ext>` are opened, so a request cannot name any other file;
  anything else is 404. It is a Projects route, so a remote host's gateway
  forwards it (`routePlain`: a binary answer with no ids).
- **Paths that record it:** a thread's live turn, the coordinator's turn, and
  a terminal session import (`importedEvents`): all go through `entryEvent`.
  agentboot decodes the blocks into `transcript.Entry.Images`; Projects stores
  them and drops the bytes.

## UI

- The call row shows the images under its line, open or not, as the same tiles
  sent files use (`ToolImageChips` → `AttachmentChips`, thumbnail fetched with
  auth). A folded run shows its calls' images under its summary line. Opening
  the run moves each image under its call.
- Click opens the existing preview (`LibraryPreview`), on its own. Images do
  not join the conversation's gallery of sent files, and the ⋯ menu has no
  attach, library or bookmark actions.
- Name: the file Read opened (`p99-before-after.png`); otherwise `image-1.png`, `image-2.png`….
- An image not stored (an event from before this change, a failed write) is
  a 404 and shows as removed.

## Not done

- No cap on a project's `tool-images/` total and no clean-up when one thread
  is deleted (files are shared by hash across threads). Revisit if it grows.
- Thumbnails load when their row (or folded run) renders. Pages of the
  thread not loaded yet fetch nothing; within loaded pages there is no
  viewport-based lazy loading.
