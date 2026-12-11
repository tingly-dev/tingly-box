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
  - On phones the product labels shorten to "Box | Projects" and the GitHub button keeps only its icon.
  - **Keyboard:** Tab reaches a switcher, ←/→ move between its options (wrapping), Home/End jump to the ends, and
    Enter opens one.
- **Remembered per browser:** a click in either switcher saves both the product and the language of the page it opens
  (`localStorage` `tingly.homepage.product` / `tingly.homepage.lang`). Only a click counts; arriving by a link does not.
  - **Only the site root redirects.** It starts with a small inline script, generated from the registry, that runs
    before anything paints.
  - The script picks the remembered product (else Tingly Box) in the remembered language. With no language picked,
    it uses the first of the browser's languages that the site has (a zh-CN browser gets `/zh/`), else English.
  - It stays on the root for a link to a section (`/#start`, as the README's links are), for unknown ids, and when
    storage throws.
  - `/projects/`, `/zh/` and the other pages are explicit deep links and never redirect.
- **Projects first screen: a scripted scene** (`src/hero/projects.ts`; markup in each language's page). It mirrors the
  Tingly Box hero: copy on the left, and on the right a project window plus a phone, playing the story in eight scenes
  (~17 s):
  1. You type the goal.
  2. The coordinator answers and three threads start, running in parallel with their own progress.
  3. One thread turns "waiting on you", a decision card appears, and the phone gets the same question over IM.
  4. The answer goes back.
  5. The first PR is merged, and the phone gets that too.
  6. Every thread ends with its PR.

  The caption line under the copy follows the scene, as the Box hero's does. It is plain DOM and CSS, with no new
  dependency and ink tones only: a turning ring for working, a pulsing filled dot for waiting, a check for done.
  - **Declarative timeline:** elements carry `data-from` / `data-until` (shown from scene n until m) and `data-states`
    ("3:working 4:waiting 5:working 7:ready"). The script only sets the scene.
  - **Without JS or under reduced motion**, the markup's own state shows: every element visible in a composed
    summary (one PR merged, one thread waiting with its card, one working, both notifications).
  - **Pacing:** it plays three rounds, then rests on the last scene; a click replays it. It pauses off screen and in a
    background tab.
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
  - browser-language matching;
  - that the inlined redirect script gives the same answer as `redirectFor` for every stored and browser combination;
  - the hero's scene and state logic.

  `script/ci/checks/homepage-build.sh` runs the tests before the build.

## Rejected

- In-page tabs, or a language toggle that swaps strings at runtime: there would be no URL per page, search engines
  would see one language, and the content would flash.
- A product menu (dropdown): it hides the other product behind a click. Two or three products fit in one control.
- Redirecting every page by the stored choice: a shared `/projects/` or `/zh/` link has to open what it names.
- A canvas or video hero for Projects: the story is UI (chat, threads, a card, a phone). DOM reads sharper, can be
  translated per language and costs no new dependency.

## Open questions

- More Projects screenshots (workspace home, a thread) in `docs/images/`. The page uses the two that exist.
- Whether to add `hreflang` alternates. They need absolute URLs, and the site's public URL is not fixed in the repo.
