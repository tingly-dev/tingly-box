# Tingly-Box

An Intelligence Orchestrator including LLM gateway, remote control and guard rails.

# Guideline

## UX-First (highest priority)

Tingly-Box is a technical product, but the product itself is the core — **UX always comes first**. Technology has to be implemented sensibly, and sometimes it must yield. When UX conflicts with implementation convenience, the direction of compromise is always to push UX further, not to dilute it.

**Before building a new feature or changing an existing one, read `.design/ux-principles.md`.** It distills 12 judgment criteria from real work and includes a checklist usable directly in PR review. New feature design and PR review should be explicitly checked against these principles; deviations require a clear justification.

## Frontend

- Use `MUI` for new frontend components; take care of `layout` when adding new pages.
- The theme, icons and page primitives (`PageLayout`, `PageHeader`, `Surface`, `EmptyState`, `DialogHeader`, `ConfirmDialog`, `CopyIconButton`) live in `frontend/packages/ui` (`@tingly/ui`), shared with the embedded Projects pages. Import them from `@tingly/ui` (`@tingly/ui/components/PageLayout`, `@tingly/ui/theme/fonts`, …) and change them there; `@/components/icons` is the one host path that stays as a re-export.
- API client code is generated (see [Build](#build)); use a placeholder function when the API doesn't exist yet.

### Icons
General UI icons come from `@/components/icons` (Tabler icons adapted to MUI via `tablerMui()`). **Do not import `@mui/icons-material` directly.**

- Prefer the predefined, MUI-named icons: `import { Close, Add, Delete, Search } from '@/components/icons'` (same API as MUI — `fontSize` / `color` semantic colors all work).
- When one isn't predefined, use the generic factory: `const Foo = tablerMui(IconFoo)` (`IconFoo` from `@tabler/icons-react`), and add it to `index.tsx` if it's worth reusing.
- Brand / provider logos still go through `BrandIcons.tsx` / `ProviderIcon.tsx` (Lobehub + custom SVG).
- See `.design/icon-hierarchy.md` for details.

# Documentation

Key design decisions and architecture notes are kept in `.design/`. Before implementing a new feature or modifying an existing subsystem, check whether a relevant `.design/*.md` file exists — it captures the rationale, trade-offs, and wiring details that are not obvious from the code alone.

# CI

Before merging, run the CI checks for what you touched locally instead of waiting on GitHub: `script/ci/run changed` (`script/ci/run list` shows every check; usage in `script/ci/README.md`). The workflows call the same scripts, and the Go checks only run daily on `main`, so this is the only pre-merge signal for Go changes. New check logic goes into a `script/ci/checks/<name>.sh` that the workflow calls, not into a `run:` block.

When changing `.github/workflows/` or `.github/actions/`, read `.github/workflows/AGENTS.md` first and lint with `script/ci/run ci-lint` (actionlint + shellcheck) before committing. What runs when, and the policy for adding checks: `.design/ci.md`.

# Pull Requests

Follow `.github/PULL_REQUEST_TEMPLATE.md` for PR title and description. The description starts at `## Summary` — no header above it and no footer after the body: no requester note, thread / session links, `---` rule, badge or hidden marker. The template's HTML comments are guidance for filling it in, not output.

# Projects

`projects/` is Projects (formerly the tingly-project repo): its own Go module in `go.work`, with its own `CLAUDE.md` and `.design/`. It never imports the root module (`task projects:boundary`); Tingly Box reaches it only through its `projects` facade.

# Remote

`remote/` is the IM access layer (bot lifecycle, pairing, access control, agent notifications). It is its own Go module (`remote/CLAUDE.md`) that imports only `imbot` and `agentboot`; Tingly Box and Projects import it, never the reverse (`task remote:boundary`). What a chat is handed to is the port in `remote/agent`; in Tingly Box every IM chat runs as a Projects workspace thread (project or folder with a workdir).

# Build

## Submodules
SDK dependencies under `libs/` (anthropic-sdk-go, openai-go, go-genai) are git submodules. If the directories are empty, run:
```bash
git submodule update --init --recursive
```

## Codegen (cross frontend and backend)
`swagger.json` / `openapi.json` and the frontend client API SDK are all generated — do not hand-edit them.

For a new API: define the backend models first, add the swagger definition, then run:
```bash
task codegen   # task swagger (backend openapi.json) + frontend `pnpm gen:api` (client sdk)
```
If codegen hasn't run yet (e.g. backend-only work in progress), leave a placeholder on the frontend side and tell the user codegen needs to run.

Example swagger definition:
```go
apiV1.DELETE("/usage/records", usageAPI.DeleteOldRecords,
        swagger.WithTags("usage"),
        swagger.WithDescription("Deletes usage records older than the specified number of days"),
        swagger.WithRequestModel(DeleteOldRecordsRequest{}),
        swagger.WithResponseModel(DeleteOldRecordsResponse{}))
```
