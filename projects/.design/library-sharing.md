# Shared libraries: a fork that uses the original's Library

> Status: **design, not built.** Waiting for approval before implementation.
> Builds on [project-fork.md](project-fork.md).

## Goal

A fork today copies the Library (or leaves it behind). The third choice is to
*share* it: both projects see one set of files, a file one adds the other
sees, and nothing is duplicated on disk. Either project can stop sharing
later and keep a copy of its own.

## What the Library is today

- On disk: `<root>/<project-id>/library/`, with `uploads/`, `outputs/<thread
  title slug>/`, the threads' scratch `.tmp/<thread-id>/` (each thread's
  TMPDIR) and the project tool cache `.cache/`.
- In the database: nothing. Attachments in transcripts are library-relative
  paths (`uploads/<id>-name`); everything else is the directory.
- Every use goes through `Layout.LibraryDir(projectID)` (≈46 call sites):
  the Library tab (list/tree/search/archive/upload/delete), attachments
  (`AttachmentPath`, `SaveAttachment`, `ResolveAttachments`), `send_file`'s
  allowed roots (`published_file.go`), the thread prompt and TMPDIR
  (`prompts.go`, `withTmpEnv`, `cleanTmp`), the Claude Code settings grants
  (`grantProjectAccess`), the sandbox mount (`sandbox.go`), history rendering
  of attachments, and thread cleanup's scratch size.
- Delete is a soft delete (#3034, `project-deletion.md`): the records stay,
  Restore brings the project back, and nothing on disk is removed. Nothing
  removes a library today.

## Model

**Options**

1. *Pointer*: `projects.library_from = <project id>` — "this project uses
   project X's library". Small, but one-sided: X is the owner, the owner
   cannot stop sharing without cutting the others off, and forks of forks
   make chains.
2. *Library as its own entity*: `projects.library_id`; projects with the same
   id share. Symmetric: no owner, any member can leave.

**Recommended: 2, with zero-move migration.**

- `projects.library_id` (text). Migration backfills `library_id = id`, so
  every existing project owns a library whose id is its own id.
- The directory of library `L` is `<root>/<L>/library` — exactly today's path
  for every existing project. Nothing moves and no stored path changes. A
  library made later for a project that leaves a share gets a fresh id `N`
  and lives at `<root>/<N>/library` (a directory that is not a project, like
  `_sessions/`).
- No `libraries` table: members are `SELECT id FROM projects WHERE
  library_id = ?`, which is all the UI and reference counting need (a short relation stays a column).

## Path resolution

`Layout` gets one hook, `LibraryOf func(projectID) string` (nil = identity, so
`Layout{Root}` in tests and every existing call keeps working).
`LibraryDir(projectID)` becomes `<root>/<LibraryOf(projectID)>/library`.
Because every user goes through `LibraryDir`, attachments, `send_file`,
grants, the sandbox mount, prompts, history rendering and search follow
without changes. The Service sets the hook from a small cache of
`project → library_id`, invalidated when a project shares or leaves.

## Read and write

**Both projects read and write** — it is one Library. A read-only copy was
considered and rejected: threads write deliverables into `outputs/`, their
TMPDIR is in the library and `send_file` copies into `uploads/`, so a
read-only member would need a second, writable library layered over the
shared one (an overlay), which is the complexity sharing is meant to avoid.

Consequences the UI must show: deleting a file in a shared library deletes it
for every member (the confirm says "shared with N projects"), and the Library
tab's live updates go to every member (the change event fans out by library).

## What stays private

| Part | In a shared library | Why |
| --- | --- | --- |
| `uploads/` | shared | the point of sharing |
| `outputs/<slug>/` | shared, but the slug gets the thread id's first 6 characters when the library is shared (`outputs/<slug>-<id6>/`) | two projects' threads with the same title must not write into one folder |
| `.tmp/<thread-id>/` | stored in the shared library, **listed per project**: the Library's scratch view shows only the project's own threads | thread ids are unique, so there is no collision; only the listing needs a filter. Keeping TMPDIR inside the library keeps `send_file` and the grants unchanged |
| `.cache/` | shared | tool caches are content-addressed; sharing them is a win |
| memory | never shared (not part of the library) | memory is per project |

## Leaving a share (copy-on-unlink)

"Stop sharing" on any member:

1. Give the project a new library id `N`, create `<root>/<N>/library`, and
   switch it at once (cache invalidated), so new writes land in its own.
2. Copy the shared library into it in the background with the fork's copy
   machinery (`library_copy.go`: staging, skip-existing so the project's own
   new files win, marker and resume, progress at `/library/copy`).
3. Its threads' scratch stays where it was (in the old library's `.tmp`);
   running threads keep their TMPDIR until they end. New threads use the new
   library.

The project whose id is the shared library's id can leave too: its library
id becomes `N` like anyone else's, and the others keep `<root>/<its id>/library`.

## Archive and delete

- Archive and (soft) delete change nothing: the library stays, the other
  members keep working, and a restored member finds it as it was.
- If removing files on delete is ever added: a library is removed only when
  no project, deleted ones included (they can be restored), references it
  (reference count = members, from the column). Until then nothing removes a
  library, shared or not.

## UI

- Copy dialog: the Library row becomes a choice of three — **Copy the files**
  (default), **Share the original's library**, **Leave it behind** — with the
  size beside it. Sharing needs no progress view: the fork is ready at once.
- Library tab header: a chip "Shared with *Origin*" (or "Shared with 2
  projects"), whose menu lists the members (links) and offers **Stop
  sharing**, which explains the copy and then shows the same progress line.
- Deleting in a shared library: the confirm names how many projects lose the
  file.
- Project settings → General shows the same "Shared with …" line.

## Risks

- **Surprise deletes**: the main one; mitigated by the confirm and the chip.
- **Concurrent edits**: two projects' threads editing the same file. Same as
  two threads of one project today; no locking is added.
- **Cache staleness of `LibraryOf`**: a stale entry sends a write to the old
  library. Invalidate on every share/leave and read through the store on a
  miss; a leave happens under the project's update lock.
- **Disk accounting** (thread cleanup's sizes) counts a shared library once
  per member; acceptable, documented in the cleanup view.
- **Absolute paths in text** (instructions, memory) of a sharing fork point at
  the source's project directory. For the shared library that is correct (it
  *is* that directory); for memory it is not shared — the fork's memory copy
  is rewritten as today.

## Size

One column and its backfill, the `Layout` hook and its cache, the scratch
listing filter, the outputs slug suffix, the live-update fan-out, a
`POST /projects/:id/library/unshare` endpoint reusing the copy machinery, the
dialog's three-way choice and the Library tab chip, plus tests (a write in one
member visible in the other; scratch listed per project; archiving one keeps
the library; unshare copies and switches). Roughly 600–900 lines over backend
and frontend — not a small change, which is why it waits for approval.

## Open questions for the owner

1. Outputs shared with a per-thread suffix (recommended), or kept private per
   project (they would then need a home outside the shared library)?
2. Should a share be allowed from a fork of a fork (joining an existing
   group), or only from a project that owns its library? Recommended: allowed;
   the fork joins the source's library id, whatever it is.
