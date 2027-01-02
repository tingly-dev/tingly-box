# @tingly/transcript: one session record for Projects and Tingly Design

Status: **implemented** (2026-12-31). Code: `frontend/packages/transcript/`.
Assessment behind it: the session-interaction extraction review (composer first,
then the record), decided with the user on 2026-12-31.

## Why

Projects' transcript was already "props only" (`@tingly/projects/transcript`),
and Tingly Design (TD) had ported it by hand at `tingly-box@3489a4dd9` into its
`agent/Conversation.tsx`. The port drifted within weeks (the user bubble went
neutral here in #3199; TD kept the blue one). Like `@tingly/composer`, the record
is now its own private workspace package with no Projects or Design logic.
Projects renders it; TD copies it unchanged with `sync-tingly-box.mjs` and adds
Design's parts as extensions.

The two packages sit side by side: `@tingly/composer` is what the person types,
`@tingly/transcript` is what was said and done. Neither imports the other; both
import only `@tingly/ui` (plus MUI, i18n, and here x-markdown and prism). A
session shell (scroll, queue, load earlier, where the composer sits) stays in
each host: Projects' and TD's layouts differ too much to share one.

## What is in it

- The model (`model.ts`): flat entries folded into blocks — tool calls paired
  with results, approvals and questions with their answers, a subagent's work
  under the call that ran it, task events, todos (`buildTranscript`, …).
- The record (`Transcript.tsx`): user bubbles, assistant Markdown, thinking,
  tool rows and runs folded to counts, approval and question cards (drafts kept
  in a `DraftStorage`), subagent cards and focus, the checklist, command
  output, the working line, time marks, message footers (time, copy).
- Markdown (`MarkdownView`, `Markdown`) on x-markdown: raw HTML shown as text,
  safe links, tables with copy-as-Markdown (`MarkdownTable`), fenced code
  through `CodeBlock` (prism, lazily loaded) or a plain block.
- References (`references.ts`, `ReferenceLink.tsx`): dormant unless the host
  provides a `ReferenceProvider` (see below).
- Small shared modules: the server clock (`serverClock.ts`), `lazyView`,
  `timeAgo` (`format.ts`), `chatTokens.ts`, `conversationStyles.ts`.

## Extension points

On `<Transcript>` / `<SubagentFocus>` / `TranscriptHostProvider`:

| Prop | What the host plugs in |
|---|---|
| `codeBlock` | A fenced block (Projects: the package's `CodeBlock`; default: plain). |
| `attachments` | A user message's files (Projects: chips with preview; default: names). |
| `messageAction` | A button beside a message's copy button, for entries the host marks `bookmarkable` with an `id` (Projects: its bookmark star). |
| `messageSource` | A line on a message saying where it came from (Projects: IM source). |
| `renderCustom` | The host's own entry kinds, drawn in place (Projects: conversation cards; TD: a turn's changed files, check result and actions). |
| `subagents` | Reads a subagent's steps on demand, focus, whole clipped calls. |
| `timeMarked={false}` | No time marks inside: a host drawing the record in pieces (TD: one `Transcript` per turn) marks time between them with the exported `timeMarks` and `TimeDivider`. |
| `rememberLabel`, `responseRecovery`, `onStopPending`, `asker`, `drafts`, `detail` | As documented in `context.tsx`. |

On `ReferenceProvider` (`ReferenceHost`): `index`, `openThread`, `threadHref`,
`threadCard`, `linkCard`, `openFile` (Projects' threads, PRs and Library
paths), and `linkTarget(href)` — a link the host opens itself (TD: a link to
one of the project's pages). Without a provider only URLs and `owner/repo#N`
link.

**Interface rule: only add.** A prop, a field of `TranscriptEntry` or a stable
class keeps its meaning. TD copies the package, so a change of meaning breaks
TD at its next sync. Stable classes and attributes: `message-footer`,
`message-actions`, `data-message-id`, `data-report-ids`, `data-host-link`.

## The shared protocol

`TranscriptEntry` is the protocol both apps speak. It is the agentboot engine's
entry: Claude Code's stream-json normalised to one row per message, thinking,
`tool_use` / `tool_result` (paired by `request_id`), `approval_*` / `ask_*`,
`task`, `usage`, `system` and `error`, with `parent` naming the subagent call.
TD's backends decode the same stream-json (core `decodeClaude`, one copy run
by Node and by Go through Goja) into its `Turn`, and map a turn to entries
before rendering; fields only TD has go to `renderCustom` entries.

### Delivery and session boundaries (2026-12-31)

Two parts of the protocol came from TD's chat and now show in both apps:

- `delivery` on a user message sent into a running turn: `queued` (waits for
  the next turn), `sent` (in this turn, not read yet — the long-standing
  `pending` note, with "Send now" where the host offers it), `read` (the agent
  took it up), `failed` (it never reached the agent). A `pending` message
  without `delivery` reads as `sent`. Projects sets `sent` and `read`; it keeps
  queued messages above the composer, so it never sends `queued`.
- A new agent session is the `command` entry `clear` (older: `new`) with
  `state: 'ok'`. Settled, it is drawn as a rule across the record ("New session
  started", `data-session-divider`): nothing above it is in the agent's
  context. Starting and failed ones stay cards. TD maps a turn that began a new
  conversation (`continued === false`) to this entry.

## Strings

The package reads `projects.transcript.*` from the host's **default**
namespace (the keys predate the package; renaming them would touch every
Projects call site for no gain). It ships `locales/{en,zh,ru}.ts`; Tingly Box
merges them through `src/i18n/locales/<lang>/projects.ts`, the standalone
Projects app through its `translation` namespace, and TD into its own default
namespace. `tKeyCoverage.test.ts` checks the package with the host bundles.

## Dependency direction

`@tingly/transcript` → MUI, `@tingly/ui`, react-i18next/i18next,
x-markdown, prism-react-renderer. `@tingly/projects` and the host app depend on
it; it never imports them, nor `@tingly/composer` (`src/boundary.test.ts`).
Projects' `utils/serverClock.ts`, `utils/lazyView.tsx` and `timeAgo` re-export
the package's, so there is one clock and one loader.
