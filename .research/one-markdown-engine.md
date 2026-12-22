# One markdown engine in Projects

`@tingly/projects` rendered Markdown with two engines: the transcript (thread
and session replies, and the coordinator conversation's replies, which render
through `Transcript` too) with `@ant-design/x-markdown` (marked + DOMPurify +
html-react-parser), and the conversation's expanded thread updates, the
library preview and the standalone chat with `react-markdown` (remark-gfm,
remark-breaks, micromark, unified). A project page downloaded both. Now every surface renders through
`transcript/MarkdownView.tsx` (x-markdown). Follow-up to
`first-visit-bundle.md` (PR #2975).

## Usages (before)

| surface | component | engine | options |
|---|---|---|---|
| thread / session / coordinator replies, reports, titles | `transcript/Markdown` | x-markdown | `escapeRawHtml`, `openLinksInNewTab`, `breaks`, CJK autolink tokenizer, code → host `codeBlock` (else plain `<pre>`), table → `TableBlock` |
| coordinator conversation: an expanded thread update's body (`ConversationPane`) | `components/Markdown` | react-markdown | GFM, remark-breaks, CJK autolink plugin, code → `CodeBlock`, table → `TableBlock`, links `rel=noreferrer` |
| standalone chat (`ChatPage`) | `components/Markdown` | react-markdown | same |
| library `.md` preview (`LibraryPreview`) | `components/Markdown conversation safe` | react-markdown | same + `safe`: links only http/https/mailto, images never loaded (alt text, address as tooltip) |

## Why x-markdown

- **Streaming.** It is built for partial text (`streaming` option, incomplete
  link/image placeholders, a tail cursor); react-markdown has none. The
  transcript does not turn the option on yet, so behaviour is unchanged.
- **Size.** Its chunk is 34 KB brotli vs 39 KB for react-markdown's, and the
  host app already ships it (Skills page, `SkillDetailColumn`), so dropping
  react-markdown removes a library from the whole app, not just Projects.
- **Safety.** Raw HTML is escaped to text (`escapeRawHtml`) and the HTML it
  produces goes through DOMPurify before React sees it; `safe` is two
  component overrides (`a`, `img`) on top.
- Code highlighting and tables were already custom components (`CodeBlock`,
  `TableBlock`) in both, so they carry over as they are.

## Output comparison

A corpus (fenced/indented/streaming code, GFM tables with alignment, nested
and task lists, bare/CJK-bounded/titled/angle/email links, remote/relative
images, raw HTML incl. `<script>` and handlers, `javascript:`/`data:`/
`file:`/`ftp:`/`tel:`/relative/anchor links, hard breaks, quotes, rules,
headings, and half-written text: open fence, half table, half link, unclosed
`**`) was rendered through every surface before and after and the DOM diffed
(classes/ids/styles stripped). Differences:

| | before (react-markdown surfaces) | after |
|---|---|---|
| wrapper | — | a `div.x-markdown` around the output (the `& > :last-child` rule now targets `& > .x-markdown > :last-child`) |
| table column alignment | `style="text-align:…"` | `align="…"`; the prose styles' `text-align:left` overrode it in the transcript, so `markdownTableSx` now honours `[align]` (alignment now shows in the transcript too) |
| link `rel` (non-safe) | `noreferrer` | `noopener noreferrer` |
| blocked link (non-safe) | `<a href="">` (underlined, clickable to the page itself) | `<a>` without `href` (not a link) |
| `ftp:` / `tel:` links (non-safe) | target removed | kept (DOMPurify allows them); `safe` still drops them |
| whitespace | `<br>\n` | `<br>` (no visual change) |

Everything else (headings, emphasis, strikethrough, lists, task boxes,
blockquotes, code blocks incl. streaming ones, escaped HTML, half-written
text, the whole `safe` output) is identical.

## Safe mode

`transcript/MarkdownView.safe.test.tsx` tests the engine directly: 17 link
forms that must lose their target (incl. entity- and whitespace-obfuscated
`javascript:`, reference definitions, autolinks, links in tables and lists),
the kept http/https/mailto links and their attributes, half-streamed unsafe
links, images (remote, empty alt, data:, relative, reference — none rendered,
only http(s) addresses as a tooltip), nested badge links, raw HTML in both
modes. With `safe` ignored, 21 of its 27 cases fail. `LibraryPreview.test.tsx`
keeps its end-to-end cases.

## Bundle, per page

Production build (`vite build --manifest`), brotli of every chunk a Projects
page needs beyond the initial set, with the markdown view and highlighter
chunks it loads (the project and folder pages preload them; the others fetch
them when a document first renders):

| page | before KB | after KB | saved |
|---|---:|---:|---:|
| ProjectPage (project, threads, conversation, library) | 236.9 | 197.4 | 39.5 |
| WorkdirPage (folder sessions) | 194.4 | 154.9 | 39.5 |
| WorkspaceHomePage, once a Markdown card renders | 198.4 | 102.6 | 95.8 |
| ProjectsPage, once Markdown renders | 200.0 | 102.8 | 97.2 |
| ImSettingsPage, once Markdown renders | 192.1 | 99.8 | 92.3 |

Pages' own code (without Markdown) is unchanged. On the last three, the old
react-markdown chunk also imported a 43 KB shared chunk (`useTranscript`,
picked by the bundler), so their Markdown cost more than the engine itself.

Reproduce: build before and after with `--manifest`, then for each page sum
the brotli size of the static import closure of the page plus
`transcript/MarkdownView` (and, before, `components/MarkdownView`) and
`components/CodeBlockView`, minus the closure of `index.html`.

## Screenshots

Mock mode (`vite --mode mock`) for the transcript, the conversation (a reply,
and an expanded thread update) and the library; the standalone Projects app
with a stubbed API for chat; one rich document injected into each. Before and
after look the same except: right-aligned table columns in transcript replies
(now honoured, as react-markdown surfaces already did), blocked links in
non-safe surfaces (no longer underlined), and list items a few pixels tighter
on the former react-markdown surfaces.
