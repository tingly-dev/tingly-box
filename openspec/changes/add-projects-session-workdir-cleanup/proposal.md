# Change: Pin and permanently delete Projects sessions and workdirs

## Why
Projects can archive sessions and folders, but it cannot permanently remove their
records and retained data. Users must clean up disk manually. Issue #3103 requests
explicit Pin and Delete actions for sessions and workdirs.

## What Changes
- Reuse the existing folder/project Star as the workdir pin; add persisted session
  pins and display pinned sessions first without changing activity timestamps.
- Add explicit permanent session deletion, separate from archive.
- Add workdir removal that deletes its Projects sessions and TB-owned data, but
  never recursively deletes the user's original directory or repository.
- Explain the deletion scope and affected sessions in confirmation dialogs.
- Refuse deletion while resources are active, pinned, or have unsafe managed
  worktree changes. Users must stop, unpin, or preserve their work first.
- Keep archive and restore available as non-destructive alternatives.

## Impact
- Affected specs: projects-resource-lifecycle (new).
- Affected code: Projects database/store, lifecycle service, HTTP modules,
  generated API schemas, frontend workdir/session actions and translations.
- No automatic cleanup, bulk deletion, disk-usage scanning, or provider-native
  transcript deletion outside TB-owned storage in this first implementation.
- Design record: `docs/design/20261210-projects-session-workdir-cleanup.md`.
- Approval status: user approved the deletion boundaries on 2026-12-10.
