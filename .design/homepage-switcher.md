# Homepage: product and language switchers, and the Tingly Projects page

> Status: implemented (`homepage/`, the GitHub Pages site). No app or backend change.

## Context

The GitHub Pages homepage (`homepage/`, Vite + TypeScript, no framework) was one English page about Tingly Box, the
gateway. Tingly Projects is the coordinator and Claude Code threads that run inside it (the Workspace power-up), and
it had no page. The user asked for three things:

- a real switcher between "Tingly Box" and "Tingly Projects", built so more products can join;
- a Projects page whose first screen is an animation of what Projects does, like the Tingly Box hero;
- a Chinese version with its own switch.

## Decisions

- **One page per product and language, each with its own URL:**

  | page | URL |
  | --- | --- |
  | Tingly Box, English | `/` |
  | Tingly Projects, English | `/projects/` |
  | Tingly Box, Chinese | `/zh/` |
  | Tingly Projects, Chinese | `/zh/projects/` |

  Each language's markup is written by hand in its own `index.html`. The pages share `src/main.ts` and
  `src/styles.css`, and each mounts only the parts it has.
  - The few strings that scripts put on the page (copy buttons, hero captions and tooltips, the "How it works" SVG,
    logo group labels) come from `tr({ en, zh })` (`src/ui/i18n.ts`), keyed on `<html lang>`.
  - Chinese pages show the Chinese names of Chinese brands (微信, 钉钉, 豆包…).
- **A registry** (`src/products.ts`):
  - `PRODUCTS`: id, name, and a tagline per language;
  - `LANGS`: id, short label, native name, `<html lang>`.

  `vite.config.ts` builds one input per product × language, and the switchers list every entry. Adding a product or a
  language means one entry plus its pages. The file has no imports, so the build, the inline script and the node tests
  can all read it.
- **Two segmented controls in the nav**, the same component and conventions:
  - **Product** sits right after the brand mark and replaces the brand name.
  - **Language** ("EN | 中文") sits quieter and smaller, before the GitHub button.
  - Every option is a plain link to the same page with one dimension changed. Switching product keeps the language,
    and switching language keeps the product.
  - A dark thumb marks the current option, the same ink-on-surface selection as the site's tab lists, with no accent
    colour of its own.
  - On a click the thumb slides to the new option, then the page opens. Browsers with cross-document view transitions
    carry the slide into the next page. Under reduced motion it just navigates.
  - Up to 1080px the product labels shorten to "Box | Projects | Design"; on phones the brand mark gives its room to the
    switchers and the GitHub button keeps only its icon (hidden under 360px).
  - **Keyboard:** Tab reaches a switcher, ←/→ move between its options (wrapping), Home/End jump to the ends, and
    Enter opens one.
- **Remembered per browser:** a click in either switcher saves both the product and the language of the page it opens
  (`localStorage` `tingly.homepage.product` / `tingly.homepage.lang`). Only a click counts; arriving by a link does not.
  - **Only the site root redirects.** It starts with a small inline script, generated from the registry, that runs
    before anything paints.
  - The script picks the remembered product (else Tingly Box) in the remembered language (else English). The
    browser's language is not asked: the English copy is the better one, so it is the default, and Chinese is the
    reader's own pick in the switcher (the user; a zh-CN browser used to get `/zh/`).
  - It stays on the root for a link to a section (`/#start`, as the README's links are), for unknown ids, and when
    storage throws.
  - `/projects/`, `/zh/` and the other pages are explicit deep links and never redirect.
- **Projects headline and copy.** The headline names the two things Projects does, then the payoff:
  - en: "One coordinator. / Parallel threads. / *Endless possibilities.*"
  - zh: 「智能协调，/ 多线并行，/ *无限可能。*」

  The eyebrow names the product: "Tingly Projects · Coordination & parallelism" (「协调与并行」). One subtitle says
  how it works: a coordinator holds the whole picture, threads run in parallel with knowledge, sandboxes and GitHub on
  hand, and decisions find you in your chat app. The page's title and share text use the same words. There is no
  caption line under the copy: the subtitle says it, and the diagram carries itself.
- **Projects first screen: an abstract diagram, top to bottom** (`src/hero/layout.ts` places and routes it,
  `src/hero/beats.ts` holds the story, `src/hero/graph.ts` draws and plays it). The layers, in order:
  1. you;
  2. four IM bots (Telegram, Lark, WeChat, DingTalk), each its own tile;
  3. Tingly Box, the coordinator (the dark T, centred);
  4. a matrix of eight thread slots, in two rows of four, the second row staggered under the gaps of the first;
  5. the resources: GitHub, knowledge, sandbox, file system.

  Tiles are in the Box hero's style.
  - **No words:** the diagram is icons only, with each tile's name as its tooltip. The copy beside it says what it
    shows.
  - **One line language:** every line runs straight down or across on shared buses, like an org chart. There is a
    bus under you, one under the bots, one under Tingly Box and one under the matrix; drops into the second row fall
    through the first row's gaps (and the other way round on the way down to resources); Tingly Box reaches a resource
    round the side. No line crosses a tile it does not connect (a test checks every route, every random flash
    included).
  - **The story plays in eight beats** as messages along the lines: a dot travels, the line goes solid, and the tile
    reached gives a small pulse.
    1. A goal comes in through a bot.
    2. Tingly Box starts threads.
    3. More threads start as the work grows; they use knowledge and the sandbox.
    4. Threads test and share files, and the first lands on GitHub.
    5. A decision goes thread → Tingly Box → a bot → you, and back.
    6. Finished threads leave and new ones fill the matrix.
    7. The work keeps flowing.
    8. Everything lands, and Tingly Box reports through a bot and writes to knowledge.
  - **Threads come and go:** a slot fills when Tingly Box's message reaches it, a dashed ring turns while the thread
    works, and when its work lands on GitHub it is ticked and leaves. The number at work rises and falls through a
    round.
  - **Information flows down and builds up:** between the story's messages, working threads flash small packets down
    to a random resource every few hundred ms. A thin bar under each resource fills as they arrive, and empties when a
    new round starts.
  - **Abstract on purpose:** the user rejected a literal UI mock (a chat window and a phone). The diagram shows how
    the parts work together, not what a screen looks like.
  - **Data, not code:** the story is beats → steps → messages. The lines drawn and the threads' lives (`lives()`) are
    derived from it.
  - **Looks:** SVG, no new dependency. Ink tones only; brand logos keep their colours.
  - **Pacing:** it plays three rounds, then rests (a click replays it), and it pauses off screen and in a background
    tab. Under reduced motion it is a still picture: the matrix at work, the bars part filled.
- **Projects below the first screen** follows the Box page's order. The install commands moved out of the hero to
  Quick start and the closing CTA:
  1. stats strip;
  2. How it works (four steps);
  3. features, with the project screenshot under them (as the Box "Agents & providers" section has its screenshot);
  4. "Follow along from your phone" with the IM logos and the bots screenshot;
  5. Quick start (install, then turn on Workspace);
  6. docs;
  7. closing CTA.

  The copy describes only what ships.
- **Chinese pages:** translated by hand, using the app's own zh terms (工作区, 扩展, 防护栏, 仪表盘, 协调者, 线程).
  - Headings set Instrument Serif first and Noto Serif SC (loaded on zh pages only) for the Chinese.
  - The italic line stays upright, because a faux-italic CJK slant reads badly.
  - Headline line height is looser for CJK.
- **Tests:** `pnpm test` (`node --test` with type stripping, no new dependency) covers:
  - the registry;
  - root math under `/tingly-box/` and `/zh/`;
  - that the inlined redirect script gives the same answer as `redirectFor` for every stored combination;
  - the hero: layer order, the threads' lives (rising, falling, leaving and refilling), and that every line runs
    down or across and crosses no tile it does not connect.

  `script/ci/checks/homepage-build.sh` runs the tests before the build.

## Tingly Design page

Tingly Design (the Design power-up) got `/design/` and `/zh/design/` as a third product, built like the Projects page.

- **Hero: ask, and see what you get** (`src/hero/design.ts`). A request types itself, a message travels to one of
  the six named kinds, and a large moving sample of that kind pops up (`src/hero/samples.ts`): real-looking words,
  figures and colour. A click on a kind shows its sample. The first version was an icon-only diagram like Projects';
  the user rejected it, because a promotion has to be understood at a glance and icons did not say what a kind makes.
  So this hero has names and concrete samples where Projects' has none.
- **Screenshots** instead of the phone section: all designs, a slide deck, a canvas (`docs/images/8-*`), taken from a
  local Tingly Box with a throwaway HOME holding tingly-design's sample projects.
- **Tingly Box page:** the images card became "Images and design" and links to the Design page, which keeps the
  six-card grid even.
- **Claims** are limited to what the embedded editor offers; standalone-only features (CLI, MCP, video export) are
  left to the Tingly Design README link.

## Rejected

- In-page tabs, or a language toggle that swaps strings at runtime: there would be no URL per page, search engines
  would see one language, and the content would flash.
- A product menu (dropdown): it hides the other product behind a click. Two or three products fit in one control.
- Picking the language from the browser: a visitor got the weaker translation without asking for it.
- Redirecting every page by the stored choice: a shared `/projects/` or `/zh/` link has to open what it names.
- A literal scene (a project window typing a goal, a decision card, a phone getting notifications): too concrete.
  The user wants the higher-level picture of nodes working together.
- Left to right, or straight diagonal lines in the top half: the user asked for top to bottom. Straight lines from you
  through the bots crossed into a mesh; buses read as one picture with the bottom half.
- Labels in the diagram and a caption line under the copy: words compete with the motion, and the subtitle already
  says it.
- Headlines that list features ("One goal. Many threads. You only make the calls."): they missed the point.
  Coordination and parallelism are the point.
- A canvas or video hero for Projects: an SVG diagram reads sharp at any size and costs no new dependency.

## Open questions

- More Projects screenshots (workspace home, a thread) in `docs/images/`. The page uses the two that exist.
- The Tingly Box page's headline (zh 「任意智能体，任意模型，全队一个 Box。」) could follow the Projects
  pattern: capability, capability, payoff. Left as it is in this PR.
- Whether to add `hreflang` alternates. They need absolute URLs, and the site's public URL is not fixed in the repo.
