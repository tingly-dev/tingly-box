# @tingly/transcript

An agent session's record — the model that folds Claude Code-shaped entries and
the components that render it — shared by Projects and Tingly Design (which
copies it with its `sync-tingly-box.mjs`). No Projects or Design logic: hosts
plug theirs in through props, slots and the `ReferenceProvider`.

What it offers, its extension points, the shared `TranscriptEntry` protocol and
the "only add" rule: [.design/transcript-package.md](../../../.design/transcript-package.md).
