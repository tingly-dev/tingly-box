# Forking a project: what the copy takes

> Status: implemented. Settings → General → Fork project. Sharing one
> library between a project and its fork is not part of this: it is to be
> discussed separately.

A fork is a new project made from an existing one. It starts like a new
project — no threads, an empty conversation, active even if the source was
paused or archived — and the source does not change. What it carries is
split into the basics, which always come along, and parts the person chooses.

## What is copied

| Part | Copied | Why |
| --- | --- | --- |
| Settings and content: every `db.Project` field classified `FieldSetting` or `FieldContent` in `project_fields.go` (goal, instructions, directories, models and efforts, permission mode, sandbox and quotas, auto-answer, skills switches, PR-conflict notice, …) | always | They define the project; a fork without them is a new project. The classification table is the one source: a new field fails a test until it is classified. |
| Grants: GitHub approvals (`github_auto`), auto-start of requested threads | never | They let work happen without the user, so they are granted per project (#3091). The dialog says so. |
| Composer skills (`.agents/skills`, `.claude/skills`, `.claude/commands`) | always | Per-project commands are settings in file form; they were missing before. |
| Library (uploads, `outputs/`) | **choice, default on** | It can be large. Default on: it is the material the project works from, and forking used to copy it. The dialog shows its file count and size so a big one can be left behind. |
| Memory | **choice, default on** | What the project learned; usually what makes a fork worth more than a new project. Off gives a fresh index. |
| Schedules | **choice, default off** | A copied schedule runs in both projects: two daily reports, two pings. Off unless asked for. Copies keep their enabled state and get a fresh next run (no catch-up of the source's missed one). |
| Library dot **folders** (`.tmp` thread scratch, `.cache` tool caches, `.git`, a copy's own `.fork-copy` staging, any other), symlinks, special files | never | Transient, per-machine or belonging to the source's threads. The Library tab shows them since #3013; the fork keeps its old rule and does not copy them. A dot **file** in a copied folder (`.env`, `outputs/x/.notes`) is a plain file and is copied, as before. Widening this is an open decision. |
| Conversation, threads, transcripts, decision cards, usage, star/pause/archive | never | A fork starts like a new project. |
| IM chat bindings | never | A chat is bound to one thread (unique per platform and chat); the source keeps its chats and the fork's conversation starts unbound. |

A part the source does not have (an empty library, no memory, no schedules)
cannot be chosen. The preview (`GET /projects/:id/fork`) walks the library
with the same rule as the copy, so the size shown is what will be copied.
A source with no library directory at all has an empty library: the
fork succeeds and no copy starts. Copied schedules are labelled `fork:<source id>` (`created_by`). A deleted
project is not found: it cannot be previewed or forked until it is
restored. The API takes `library`, `memory`, `schedules` as optional
booleans; left out they keep the old behaviour (library and memory, no
schedules).

## Paths in the copy point at the copy

Attachments in transcripts are library-relative (`uploads/<id>-name`), and
the conversation is not copied, so no stored reference needs rewriting. Free
text can name an absolute path, though: instructions, the goal, memory files
and schedule prompts that say `<root>/<source-id>/library/...`. The fork
rewrites the source's project directory to its own in all of them, so a
thread of the fork never reads or writes the source's files. Project ids are
UUIDs, so the replacement cannot hit anything else.

## The library is copied in the background

Everything except the library is copied before `POST /projects/:id/fork`
returns. The library may be gigabytes, so the request starts a background
copy and returns `{project, library_copy}`; `GET /projects/:id/library/copy`
reports `{state: copying|done|failed, files, files_total, bytes, bytes_total,
error}`. The dialog turns into a progress view and opens the fork when the
copy is done; "Open the fork" opens it at once and Close leaves the copy to
the background.

- **No half-written files in the Library.** Each file is copied into the
  hidden `library/.fork-copy/` and renamed into place.
- **The fork's own files win.** A file already at the destination is skipped:
  the fork wrote it itself (an upload, a thread's output) or a resumed copy
  wrote it before.
- **Resumable.** `library-copy.json` in the fork's directory names the source
  while the copy runs. `Service.Stop` cancels the copy and leaves the marker;
  the next `Start` resumes it. A file is copied in 64 MiB pieces and the copy
  stops between them, so a shutdown does not wait for a large file (the
  half-copied staging file is removed and copied again on resume). Done or failed, the marker goes (a failure such
  as a full disk would only fail again).
- **Nothing outside the two libraries.** The copy is written by the server,
  not inside a thread's sandbox, while the fork's threads may already be
  running. Both sides go through an `os.Root` under the Library's policy
  (`library_root.go`): the source file is opened by `openRootFile` (a regular
  file reached without a link, still the one its name says), and no
  component of the destination path, staging folder included, may be a link.
  A path that is a link on either side is skipped like any link; a linked
  staging folder fails the copy. Memory and skills are copied the same way.
- **No hard links.** Threads edit library files in place, so a hard link
  would change the source with the copy. `io.Copy` between files uses
  `copy_file_range`, which on btrfs/XFS clones extents instead of writing the
  data again; elsewhere it is a kernel-side copy.
- A failed copy keeps the fork (its settings, memory, schedules are fine) and
  says so in the dialog, with the way into the fork.

The in-memory status is lost on restart (the marker is not): after a restart
a finished copy reads as an empty state, which the dialog treats as done.

On a remote host the gateway forwards the preview, the fork and the copy
status (each declared `swagger.WithRemoteClass(swagger.RemoteRewrite)`); ids are prefixed recursively, so the
nested `project.id` and `library_copy.source_project_id` name the host's
projects.
