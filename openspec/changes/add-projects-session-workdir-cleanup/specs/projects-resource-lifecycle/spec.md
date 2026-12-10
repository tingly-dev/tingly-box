## ADDED Requirements

### Requirement: Pin retained resources
Projects SHALL persist session pins, reuse the existing workdir Star for workdir
pinning, and show pinned resources before unpinned resources without changing
their activity timestamps.

#### Scenario: Pin survives reload
- **WHEN** a user pins a session or workdir and reloads Projects
- **THEN** the resource remains pinned and its last-activity timestamp is unchanged.

### Requirement: Permanently delete a session
Projects SHALL provide an explicit confirmed session deletion action that removes
its records and exclusively owned TB-managed data, independently of archive.

#### Scenario: Delete an inactive unpinned session
- **WHEN** a user confirms deletion of an inactive, unpinned session without unsafe worktree changes
- **THEN** its records and exclusively owned TB-managed data are removed
- **AND** other sessions and the user's original directory are preserved.

#### Scenario: Refuse unsafe session deletion
- **WHEN** a session is active, pinned, or has unsafe managed worktree changes
- **THEN** deletion is refused with an actionable explanation and its data is retained.

### Requirement: Explicit workdir removal scope
Projects SHALL offer confirmed workdir removal with an explicit list or count of
affected sessions and SHALL remove only Projects records and TB-owned data.

#### Scenario: Remove a workdir from Projects
- **WHEN** a user confirms removal of a workdir whose affected sessions are safe to delete
- **THEN** its Projects records and owned session data are removed
- **AND** the original user directory, repository and data shared with other resources remain intact.

#### Scenario: Retained or active resources block removal
- **WHEN** the workdir or an affected session is pinned, active, or has unsafe managed worktree changes
- **THEN** removal is refused before destructive cleanup with an explanation of the blockers.

### Requirement: Safe cleanup failures
Projects SHALL report filesystem cleanup failures and retain sufficient ownership
metadata to retry cleanup rather than silently reporting a successful deletion.

#### Scenario: Filesystem cleanup fails
- **WHEN** owned data cannot be removed
- **THEN** the operation reports the failure and preserves sufficient metadata for a retry.
