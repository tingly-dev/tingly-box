# Tingly-Box

An Intelligence Orchestrator including LLM gateway, remote control and guard rails.

# Guideline

## UX-First

The product comes first: when UX conflicts with implementation convenience, lean towards better UX. Before building or changing a feature, read `.design/ux-principles.md` (judgment criteria and a PR-review checklist).

## Frontend

Use MUI. Shared theme, icons and page primitives live in `@tingly/ui` (`frontend/packages/ui`); icons come from `@/components/icons`, not `@mui/icons-material`. More in `frontend/CLAUDE.md`.

# Documentation

Design decisions and architecture notes are in `.design/`. Before changing a subsystem, check for a relevant `.design/*.md`, and update it when your change alters what it says.

# Issues

A scheduled sweep (every 5 hours) triages and advances issues in tingly-box and tingly-design with `.claude/skills/issue-resolve/SKILL.md`: team issues go to analysis and a draft PR, external issues get a short evaluation and wait for a maintainer. Its stage lives in a hidden `<!-- issue-resolve stage=… -->` marker on its issue comments. See `.design/issue-resolve.md`.

# CI

The CI checks live in `script/ci/` and can be run locally; when you change code, `script/ci/run changed` runs the ones your branch touches (Go checks don't run on PRs). Usage and adding a check: `script/ci/README.md`; what runs when: `.design/ci.md`; editing workflows: `.github/workflows/AGENTS.md`. Run it with the host's existing Go and pnpm caches; don't point `GOCACHE`, `GOMODCACHE` or the pnpm store at new directories.

# Pull Requests

Follow `.github/PULL_REQUEST_TEMPLATE.md` for the PR title and description.

# Modules

- `projects/` is Projects, its own Go module with its own `CLAUDE.md` and `.design/`. Tingly Box reaches it only through its `projects` facade.
- `remote/` is the IM access layer, its own Go module (`remote/CLAUDE.md`). Tingly Box and Projects import it, never the reverse; in Tingly Box every IM chat runs as a Projects thread.
- `agentboot` (the Claude Code runtime: engine, pool, process) is its own repository, `github.com/tingly-dev/agentboot`, pinned (a tagged version) in each module's `go.mod`. It knows nothing of sandboxes: Projects wraps launches in its `sandboxFactory` (`LaunchExtra`). To change it, work in a clone of that repo, push, tag it, then bump the version here.

# Build

- SDKs under `libs/` are git submodules; if they are empty, run `git submodule update --init --recursive`.
- `openapi.json` / `swagger.json` and the frontend API client are generated; don't hand-edit them. For a new API, define the backend models and the swagger route (example: `swagger/router_example_test.go`), then run `task codegen`. If it hasn't run yet, use a placeholder on the frontend side and say codegen is needed.
