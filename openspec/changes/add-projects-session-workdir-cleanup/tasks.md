## 1. Approval
- [x] 1.1 Review and approve the proposal and destructive-operation boundaries.

## 2. Implementation (after approval)
- [ ] 2.1 Commit the design record before implementation.
- [ ] 2.2 Persist session pins and reuse workdir Star without changing activity timestamps.
- [ ] 2.3 Implement guarded session deletion and TB-owned data cleanup.
- [ ] 2.4 Implement guarded workdir removal with explicit affected-session scope.
- [ ] 2.5 Add HTTP actions and regenerate API schemas using project codegen.
- [ ] 2.6 Add UI actions, pin ordering, confirmation dialogs and English/Chinese translations.

## 3. Verification and delivery
- [ ] 3.1 Add lifecycle/store/API tests for pins, cleanup, shared directories and refusal cases.
- [ ] 3.2 Add UI tests for pinning, deletion confirmation and error feedback.
- [ ] 3.3 Run Projects verification, frontend checks, and visually inspect the UI.
- [ ] 3.4 Run `task cli:build` against isolated configuration and review the final diff.
- [ ] 3.5 Push the branch and open a PR referencing #3103.
