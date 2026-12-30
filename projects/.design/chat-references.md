# References in chat: URLs, issues and PRs, threads

> Status: **built**. Related: [thread-numbering.md](./thread-numbering.md) (PR #3002: why a bare `#N` is not a thread), [github-tools.md](./github-tools.md) (the issue and PR records the links read), [message-channel.md](./message-channel.md) (`#N` in IM). References are by file and function name.

## Problem

The coordinator conversation, a thread's transcript and a folder session say "PR #214", "#3 Retry budget in the SDK", "acme/app#12" and paste GitHub URLs, and none of it was clickable. `#N` is the hard part: GitHub writes PRs as a bare `#N` (commit titles, "(#2994)"), and threads are numbered `#N` too, in the same chat.

## Rules

All of them live in one module, `frontend/packages/projects/src/transcript/references.ts` (`linkify`, `githubLabel`), with its table tests in `references.test.ts`. A change of syntax (threads shown as `T13`, see thread-numbering.md stage 2) touches only that module.

| Text | Links to | Only when |
|---|---|---|
| `https://…`, `[text](https://…)`, `mailto:` | the URL, new tab, `rel="noopener noreferrer"` | always; other schemes stay as before (`safe`: text only) |
| bare `https://github.com/o/r/pull/N` or `/issues/N` (optionally `#fragment`) | the URL, shown as `PR #N` / `issue #N` in the repository in focus, else `o/r#N` | the link text is the URL itself; explicit link text is kept |
| `owner/repo#N` | `github.com/owner/repo/issues/N` (GitHub redirects to the PR), or the recorded URL | always |
| `PR #N`, `PR#N`, `pr #N`, `pull request #N`, `issue #N` | the item #N the same message links to by URL; else the recorded #N (in the repository in focus first, else in the one repository it was recorded in); else #N of the repository in focus | one of these is known |
| `thread #N`, `线程 #N` | thread N | it exists in this project |
| `#N <its exact title>` (also `[#N Title]`, the IM tag) | thread N, the title included | the title after `#N` is thread N's title, whole word |
| `#N <id prefix>` (the coordinator's `#3 a1b2c3d4`) | thread N | thread N's id starts with that prefix (4+ hex) |
| bare `#N` | GitHub, that item | the message links to #N by URL, or a thread of the project recorded #N (in the repository in focus, or in one repository only) |
| bare `#N` otherwise | nothing (text) | |

Never linked: inside code spans and fenced blocks, inside a link's text, raw HTML (escaped), in the middle of a word or path (`abc#1`, `a/b/c#1`), after `&`, `#`, `/`, `.` (`&#123;`, `##1`), before an ASCII word character (`#12ab`, so hex colours). CJK text and full-width punctuation around a reference are fine (`见PR #12，然后`). A qualified reference that resolves to nothing stays text as a whole: `thread #9` never falls back to PR #9.

**Why a bare `#N` is not a thread.** This follows thread-numbering.md: a bare number is GitHub's in most text that reaches a chat, so taking it for a thread links commit titles to the wrong place. A thread is linked only when the text says so (`thread #N`) or carries proof (its title or id prefix, as the coordinator and IM write it). The one bare `#N` we can resolve is one a thread recorded, because then we know.

**Why a recorded or linked item beats the repository in focus.** A thread on one repository may open a PR in another (github-tools.md, "Opened with gh"): its report says "opened PR #13: https://github.com/o/ssh/pull/13", and taking that "PR #13" for #13 of the thread's own repository opened a wrong page. The message's own URLs (`withMentions`, collected from the message's link tokens by `referenceTokens.ts`) and the items the project recorded are facts; the repository in focus is only a default.

### The repository in focus

- In a thread's transcript: the repository of the thread (`Thread.repo_path` → the project's `github_repos`), else the one repository its own links are in.
- In the coordinator conversation: the project's only GitHub repository, counting the git directories' origins and the repositories threads recorded links in. With two or more, there is none: only qualified references and recorded numbers link.
- A folder session: the folder's sessions and their recorded links (folders have no `github_repos`).

The server derives `ProjectDetailResponse.github_repos` (path → owner/name) from the remote page each git directory saved when it was added (`Repo.RemoteURL`, see `RemoteURL`/`WebURL`; `GitHubRepos` in `projects/internal/project/github_repos.go`). Reading a project runs no git and makes no GitHub call, nor does a hover. A directory saved before remote pages were recorded, or whose origin is an SSH host alias, has no page until its remotes are read again (project settings), so its "PR #N" links only when a thread recorded that number.

## Wiring

- `transcript/referenceTokens.ts`: a marked `processAllTokens` hook splits every text token (never `code`, `codespan`, `link`, `image`, `html`) with `linkify` into text and `tbref` tokens, rendered as `<tb-ref data-…>`. The character before a text token is passed in for the boundary rule. It re-runs on each parse, so a streaming reply links `PR #12` once its digits arrive.
- `transcript/MarkdownView.tsx`: maps `tb-ref` to `ReferenceTag` and `a` to `MessageLink` / `SafeLink`; the config (with the hook) is built once per index (`WeakMap`). `safe` documents (Library preview) read no references.
- `transcript/ReferenceLink.tsx`: `ReferenceProvider` / `useReferences` (index, `openThread`, `threadHref`, hover cards). A thread link is an `<a href="…?thread=id">`; a plain click opens it in the page, a modified click is left to the browser. Without a provider only URLs and `owner/repo#N` link.
- `components/project/useProjectReferences.tsx`: builds the index from the project's threads, `github_repos` and recorded links. The index changes only when threads, titles, repositories or links change, not on a status change, so messages are not parsed again; the hover cards (thread: state mark, `#N title`, status; recorded PR or issue: icon, title, where it stands) read the latest data.
- `ProjectPage` provides the project's index around the page and the focused one around `ThreadPanel`; `WorkdirPage` provides the folder's sessions.

## Library files

A file a thread wrote to the project library is named by its absolute path (`…/<project id>/library/outputs/x/report.md`) or, by the coordinator's tools, as `library/outputs/x/report.md`. Both link, and a click shows the file in the Library window (`ProjectPage.openLibraryFile`): its folders open, the row is selected and scrolled to, and a previewable file opens its preview. A path that is not there says so.

- `transcript/libraryPaths.ts` holds the rule: an absolute path whose folder before `library/` is this project's id (a remote host's `host~` prefix is not part of it), or `library/` where a path starts (`src/library/x` and `mylibrary/x` do not link). Whitespace, quotes, brackets and CJK punctuation end a path; trailing `.,;:!?` and `/` are dropped.
- Where: plain text (`linkify` takes the paths out first, `Ref` type `file`), an inline code span that is only a path (a trailing `:line[:col]` is dropped), and a Markdown link whose target is one (`file://` and percent-encoding allowed). Never inside fenced code, and never in a `safe` document.
- It needs the host's `openFile` and the index's `library`; without them nothing links. The same `openFile` is what other surfaces (a sent file's "Show in Library") call.

## Later

- Threads as `T13` (thread-numbering.md stage 2): one more alternative in `PATTERN`, linked when the thread exists.
- A hover card for a PR no thread recorded would need a GitHub read; not done (rate budget, PR #2999).
