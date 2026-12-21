# Workdir groups: more than one workdir per directory

Status: accepted (2026-12-21). Updates [projects-sessions.md](./projects-sessions.md), which made a folder's
path unique.

## Why

A workdir (工作目录, a `projects.type=folder` row) was one per directory: the path was its identity. The user
wants to open the same directory as two workdirs and manage them apart, for example one for reviews and one for
feature work, each with its own sessions, settings and IM chats.

## Decisions

**D1. A group is a folder project; its id is the identity, the path is an attribute.** No new table and no new
column: a folder project already has a stable `id` and a `name`. Two groups of `/w/app` are two `projects` rows
with the same `path` and different ids. Sessions (`threads.project_id`), settings (the project's columns and
`config_json`), uploads (per project) and bindings (`channel_bindings.target_project_id`) already hang off the id,
so each group keeps its own without schema work. Thread numbers (`#N`) are per group.

**D2. The name tells groups apart.** The first group of a folder is named after the folder, as before. A new
group defaults to `<folder> (2)`, `(3)`, …, the first name not used by a live group of that folder (the server
and the dialog compute the same suggestion). The sidebar row shows the name; its hover reads `name · path` when the
name is not the folder's own. The page header shows the name over the path. Rename uses the same
`PATCH /projects/{id} {name}` a project uses.

**D3. Path-only look-ups pick the folder's *primary* group: the oldest live group (created_at, then rowid); if
every group is archived, the oldest archived one.** `Store.FindFolder` / `OpenFolder` and the frontend's
`pickGroup` follow this rule, so:

- `POST /projects {type: folder, path}` without `new_group` opens the primary group (or creates the first), as it
  always did. Composer-picked folders, attachments and the home page's "start in folder" go through it.
- An IM `/cd <path>` (and the bot's folder picker, which lists each path once) waits in the primary group.
- A URL with only `?path=` (old links, bookmarks) opens the primary group.

We did not ask the user at those points: every such caller predates groups, and the primary group is the one that
existing data already lives in, so behaviour for single-group folders is unchanged.

**D4. Look-ups that know the group use its id.**

- The Workdir page URL is `?path=<dir>&group=<project id>` (`groupHref`); `path` stays so the host's router and
  remote hosts (`<host>~<id>`) need no change. Every link the app builds (sidebar, cards, notifications, home
  recents, IM destinations, remote-host rows) carries `group`.
- A chat bound to a group from the web (`BindChannel` with the group's id) stores `target_project_id`; when it
  starts a session, `/new`s or lists sessions, it uses that group (`channelFolderGroup`), rejecting stale targets rather than redirecting
  messages to a sibling. An explicit group URL likewise never falls back to another group. The binding list joins the folder group by
  that target first, so a chat is one row even when its folder has two groups.
- Importing a terminal Claude Code session happens from a group's menu and imports into that group; "a project
  imports a session once" is per group, so each group can hold its own copy.

**D5. `new_group` is explicit.** `CreateProjectRequest.new_group` adds another group even when the folder has one;
the Add Workdir dialog sets it only after showing the user the folder's existing groups (with a name field and an
"Open <existing>" button beside "Add another group"). Picking a folder that has no group still adds it at once.

**D6. Remove is per group.** Remove (archive) acts on one group: it stops and unbinds that group's sessions and
chats only. A legacy pending binding that has no `target_project_id` and only a folder path goes with the folder's
last live group, not with whichever group is archived first.

**D7. Migration.** The unique index `idx_projects_path` is dropped and replaced by a plain index
(`idx_projects_folder_path`). Rows are untouched: every existing folder is its folder's only group and so its
primary group, its name stays, and bindings backfilled with `target_project_id` keep pointing at it. The
migration is additive and idempotent (`DROP INDEX IF EXISTS` / `CREATE INDEX IF NOT EXISTS`).

## Not done here

- An IM-side group picker (`/cd` chooses a path; the path's primary group wins). Binding a chat to a specific group
  is done from the group's page on the web.
- Workdir settings: a group has no settings page of its own yet (permission mode etc. are per session). The
  per-group columns exist; aligning Workdir with Projects' settings dialog is a follow-up.

## Tests

- `projects/internal/db/folder_groups_test.go`: two groups with separate sessions and numbering, primary-group
  rule incl. archive/delete, suggestions, bindings listed once and removed per group, legacy binding, migration
  from a database with the unique index.
- `projects/internal/project/folder_groups_test.go`: `Create` with and without `NewGroup`, IM chats starting in
  their own group vs the path's group, `/new` staying in the group, archiving one group.
- Frontend: `utils/folderGroups.test.ts`, sidebar rows and active group, Add Workdir dialog, Workdir page scope,
  rename and remove per group.
