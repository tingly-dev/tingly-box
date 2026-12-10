# Projects session/workdir pinning and cleanup

Date: 2026-12-10. Issue: #3103. Status: implemented on 2026-12-10; approved deletion boundaries retained.

## Context
Folder entries are Projects records with a user directory path; sessions are
threads. Workdir Star and archive already exist. Archive is not permanent deletion
and can retain records and files. Cleanup must not equate deleting a Projects
entry with permission to delete the user's repository.

## Proposed UX
- Reuse workdir Star rather than introducing a second competing pin state.
- Add session Pin/Unpin and put pinned sessions first within their existing groups.
- Provide Delete separately from Archive and describe permanent data loss.
- Workdir deletion shows its path and affected session count; explicitly state
  that the original folder is retained.
- Require unpinning before deletion, including pins on affected child sessions.
- Report active work and dirty managed worktrees as blockers, not implicit force options.
- Keep all strings in both English and Chinese and use existing shared UI primitives.

## Ownership and deletion boundary
- Only delete data demonstrably owned by the targeted Projects resource.
- Never recursively remove a session's arbitrary cwd or a folder's original path.
- Remove managed Git worktrees through the existing Git lifecycle helpers; retain
  branches and reject uncommitted work rather than forcing removal.
- Preserve shared resources and validate ownership/containment before filesystem cleanup.
- Close only inactive target sessions before cleanup. Coordinate with lifecycle
  operations so another turn cannot start between the safety check and deletion.
- Remove associated database rows consistently, including links and dependent
  session records. Cleanup failures must remain visible and retryable.
- Provider-native transcripts outside TB-owned storage are not deleted by this feature.

## Non-goals
Automatic eviction, bulk cleanup, disk-usage scanning, deleting user source
directories, deleting arbitrary provider homes, and project/coordinator deletion.

## Verification
Use temporary directories and isolated databases only. Verify pin persistence and
stable activity timestamps; deletion of owned files; preservation of original,
shared and unrelated paths; dirty/active/pinned refusal; and retryable failures.
Exercise HTTP behavior and UI confirmations. Regenerate API schemas, verify the
Projects module boundary, and run the required CLI build with isolated config so
schema generation cannot migrate the user's live TB data.

## Implementation notes
- Folder sessions (including imported local histories) use a persisted `pinned`
  flag. Existing workdir `starred` metadata is reused and shown ahead of other folders.
- `DELETE /threads/{id}` now accepts an inactive unpinned folder session without
  requiring archive; existing project-worker archive/branch cleanup is unchanged.
- `DELETE /projects/{id}/workdir` requires the complete confirmed `session_ids`,
  including archives. Any list change is a conflict, not implicit consent to remove
  a newly created session. Existing `DELETE /projects/{id}` still means archive.
- Session admission, native-history import, pinning and deletion share lifecycle
  locks. Folder deletion checks every child before any destructive cleanup.
- Session cleanup removes its scratch and settings plus transactional dependent
  records, retaining shared library files. Workdir cleanup also removes its owned
  library/data directory. It never follows a user cwd for recursive removal.
- Cleanup uses `os.Root`, refuses intermediate symlinks, and checks saved user
  directories (including archives and canonical path aliases) before removing data.
  Failures retain the remaining resource metadata for retry; folder cleanup is
  not an all-or-nothing filesystem transaction.
- No VACUUM is run on the shared SQLite database; deleted pages are reusable,
  but the database file is not promised to shrink immediately. Native Claude
  histories outside TB and original user directories are deliberately retained.
