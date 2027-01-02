# Tingly Box frontend

Run commands from `frontend/`. Use `pnpm install`, then `pnpm gen:api` to generate
the host client types from `../openapi.json`. Start the app with `pnpm dev` or use
`pnpm dev:mock` for local fixtures.

## Where code lives

| Path | Responsibility |
| --- | --- |
| `src/features/<domain>/` | Host pages, components, hooks and API calls for one business domain. Each domain's `index.ts` lists its public modules. |
| `src/routes/`, `src/layout/` | Route loading, navigation and the host frame. |
| `packages/projects/` | Standalone Projects app and the views embedded by the host. Host integration lives in `src/features/projects/`. |
| `packages/composer/` | The message box Projects and Tingly Design share (`@tingly/composer`, [design](../.design/composer-package.md)). |
| `packages/transcript/` | The session record Projects and Tingly Design share (`@tingly/transcript`, [design](../.design/transcript-package.md)). |
| `packages/ui/` | Shared MUI theme, icons, primitives and hooks. |
| `packages/vision/` | Browser image, video, GIF and archive processing. |
| `packages/mannequin/` | Pose library, rig and WebGL renderer. |

Use relative imports inside a package. Across packages use a name and subpath
listed in the target's `package.json` exports. For example, the host loads
`@tingly/projects/pages/ProjectPage` as a separate route chunk. Keep the
corresponding page entry in `packages/projects/src/pages/`.

## Projects UI

Under `packages/projects/src/components/`, `home/` holds the landing page's
learning panel and recent threads. Use `panes/` for shared layout mechanics
such as split views, floating windows and resizing. Project placement controls
and drag state live in `project/`.

Within `packages/projects/src/components/project/`, keep project-wide views
such as `OverviewPane` and `NeedsYouView` at the top level. Put tests beside
the code they cover.

| Directory | Contents |
| --- | --- |
| `conversation/` | Conversation pane, composer controls, message history, decisions and transcript mapping |
| `threads/` | Thread panel, lists, boards, selection, status, activity and operations |
| `library/` | Library tree, previews, published files and folder deletion |
| `links/` | Project and thread links, conflict badges, PR review and merge dialogs |
| `diff/` | Diff viewer and rendering helpers |
| `settings/` | Project creation, defaults, configuration, scheduling, forks and deletion |

### Projects entry points

- `ProjectsHomePage` is the embedded landing page at `/workspace`. The standalone
  app uses `HomePage` to start a chat. Existing bookmarks, storage keys and
  translation keys keep their original spelling.
- Load the four embedded pages through the explicit `@tingly/projects/pages/`
  entries listed in `packages/projects/package.json`. Keep the root entry
  focused on bindings used by the host.
- Inside Projects, use `PaneLayout`, `useSidePane` and `SidePane` for side panes,
  and `SplitView` for two projects.
- Import the enablement hint from `@tingly/projects/im-hint`.
- The Workspace navigation group covers both Design and Projects.
  `workspace_mode` selects a shared directory or a Git worktree.

## Verification

Run `pnpm lint`, `pnpm typecheck` and `pnpm test` from this directory to check
the host and workspace packages together. Run `pnpm build` for the production
bundle. See [frontend conventions](CLAUDE.md) for import rules, code splitting
and the shared UI, and [the refactor notes](../.design/frontend-refactor.md)
for the migration history.
