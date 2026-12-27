# Projects (tingly-project)

A local replica of Claude's redesigned Projects: one conversation with a
coordinator that runs parallel Claude Code threads in git worktrees, on top of
Tingly Box. It lives in `projects/` of the tingly-box repo as its own Go module
(`github.com/tingly-dev/tingly-box/projects`) and still builds on its own as the
`tingly-project` binary. Same stack and conventions as tingly-box; this file adds
what is specific to Projects.

Research lives in `.research/`, design in `.design/`. Run tasks from the repo
root as `task projects:<name>`, or as `task <name>` inside `projects/`.

# Guideline

## UX-First (highest priority)

The product comes first. When UX conflicts with implementation convenience, push
UX further. **Before building or changing a feature, read
`../.design/ux-principles.md`** (shared with Tingly Box) and check the change
against its checklist.

**Before changing project behaviour, read `.research/claude-projects.md`
(what Claude's Projects are and how people use them) and `.design/projects.md`
(what we replicate, the MVP cut, and the architecture).** Keep parity with the
official experience where the design marks it in scope, and keep vocabulary
fixed: Project, Conversation, Coordinator, Thread, Overview, Library, Memory,
Instructions, Goal.

## Backend

- HTTP modules live in `internal/server/module/*` and implement `module.Module`.
  `internal/server/server_modules.go` is the only place modules are wired; the
  server and OpenAPI generation both use it.
- Errors use one shape, `{"error": "..."}`, via `module/apierr`.
- Metadata edits (rename, star, move) must not bump a conversation's
  `updated_at`; use the `*Meta` / `Set*` store helpers.
- The coordinator and threads are Claude Code sessions (agentboot); the coordinator acts only through the Projects MCP tools. Nothing in `projects` calls a model directly. `internal/llm` is a plain model client used only by the standalone app's Chats and connection test.
- Tests script the coordinator's session with `internal/coordtest` (calls the real MCP tools) on top of `agentboot/engine/enginetest`.
- `projects` is the embedding facade (`New` / `Register` / `Start` / `Host`); this module never imports Tingly Box's root module (`task projects:boundary`, also run in CI). It may import the `remote` module, but only its ports and vocabulary (`remote/agent`, `remote/interaction`): `*App` implements `agent.Chat`, and the IM bridge itself lives in the host.
- Every route declares how a host's remote-hosts gateway treats it: `remoteclass.With(remoteclass.Rewrite)` (answer carries entity ids), `Plain` (forwarded as is) or `Local` (this machine only). `task codegen` fails naming a route without one (Tingly Box `.design/remote-hosts.md` D16).
- A list in a response is `[]`, never `null` (a Go nil slice marshals to null, and the web client reads `.length` / `.map` on it unchecked): build it with `make` or `[]T{}`, not `var x []T`. `TestResponsesOfAnEmptyWorkspaceCarryNoNull` reads the responses of an empty workspace and fails on a null; add a new endpoint to it. The frontend side is `frontend/scripts/check-api-arrays.mjs` (in `pnpm lint`), which flags an unguarded read of a list on an API entity.
- Every Projects route lives under `/api/v1/projects`: projects and their thread lists, and `/api/v1/projects/threads/:id…` for everything addressed by a thread id (the old `/api/v1/threads…` paths are kept, outside the spec, for one release). One prefix lets a host gate or route all of Projects in one place. Settings, Chats and health sit outside it and are standalone-only (`build` in `server_modules.go`).

## Frontend

The web UI is `frontend/packages/projects` (`@tingly/projects`) in the repo's pnpm
workspace; `task projects:frontend` builds it into `web/dist`, which the binary
embeds. Imports inside the package are relative (the workspace's `@/` belongs
to Tingly Box's app).

- Use MUI for components. Every page in `src/routes/appRoutes.tsx` is `lazy()`.
- Icons come from the package's `components/icons` (Tabler via `tablerMui()`); do not import
  `@mui/icons-material` directly.
- Toasts: `useNotify()`. Copy feedback: `useCopyFeedback()`.
- Every user-facing string goes through i18n, in both `en.ts` and `zh.ts`
  (`zh.ts` is type-checked against `en.ts`).
- `localStorage` only for per-browser conveniences, via `utils/storage`.
- The look is Tingly Box's `@tingly/ui` (theme, icons, `PageHeader`, `EmptyState`,
  `ConfirmDialog`, …), from `frontend/packages/ui`. Change it there; build pages
  from its primitives.

# Cross frontend and backend

`openapi.json` and `frontend/packages/projects/src/client/schema.d.ts` are generated — never
hand-edit them. After changing API models or routes:

```bash
task codegen   # go run ./cmd/tingly-project swagger + pnpm gen:api
```

# Pull Requests

Same as the repo root: follow its `.github/PULL_REQUEST_TEMPLATE.md`.

# Verify

```bash
task projects:test   # from the repo root
```
