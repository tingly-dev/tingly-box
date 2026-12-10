## 1. Approval
- [x] 1.1 Review and approve the proposal and destructive-operation boundaries.

## 2. Implementation (after approval)
- [x] 2.1 Commit the design record before implementation.
- [x] 2.2 Persist session pins and reuse workdir Star without changing activity timestamps.
- [x] 2.3 Implement guarded session deletion and TB-owned data cleanup.
- [x] 2.4 Implement guarded workdir removal with explicit affected-session scope.
- [x] 2.5 Add HTTP actions and regenerate API schemas using project codegen.
- [x] 2.6 Add UI actions, pin ordering, confirmation dialogs and English/Chinese translations.

## 3. Verification and delivery
- [x] 3.1 Add lifecycle/store/API tests for pins, cleanup, shared directories and refusal cases.
- [x] 3.2 Add UI tests for pinning, deletion confirmation and error feedback.
- [x] 3.3 Run Projects verification, frontend checks, and visually inspect the UI.
- [x] 3.4 Run `task cli:build` against isolated configuration and review the final diff.
- [x] 3.5 Push the branch and open a PR referencing #3103.

## Validation record
- Projects module boundary verified from the full dependency list. The existing
  `projects:boundary` task returns non-zero when its grep finds no root-module
  import; equivalent vet/full Go tests ran via a temporary Taskfile.
- Full backend tests and vet passed with `TMPDIR=/private/tmp` (macOS path aliases).
- Frontend typecheck/lint and all 120 files / 1322 tests passed (`TZ=UTC`).
- `task cli:build` passed with isolated HOME and reduced compilation concurrency.
- Mock-only desktop/mobile screenshots and the deletion confirmation were inspected;
  browser reported no page errors. No live user TB instance was modified for testing.

PR: https://github.com/tingly-dev/tingly-box/pull/3106
