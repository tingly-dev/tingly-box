# @tingly/composer

The message box Projects writes in, and Tingly Design copies (through its
`sync-tingly-box.mjs`) to build its request bar. The core has no Projects or
Design logic: hosts plug theirs in through props and slots.

What the core offers, its extension points, its strings and the "only add"
rule for its interface: [.design/composer-package.md](../../../.design/composer-package.md).

**Attachment fields are a contract.** `ComposerAttachment`'s `{ name, path }` goes
unchanged into the conversation record (`TranscriptAttachment`): don't rename
these two fields.
