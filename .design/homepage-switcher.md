# Homepage product switcher and the Tingly Projects page

> Status: implemented (`homepage/`, the GitHub Pages site). No app or backend change.

## Context

The GitHub Pages homepage (`homepage/`, Vite + TypeScript, no framework) was one page about Tingly Box, the gateway.
Tingly Projects is the coordinator and Claude Code threads that run inside it (the Workspace power-up), and it had
no page. The user asked for a real switcher on the homepage between "Tingly Box" and "Tingly Projects", built so more
products can join, and for a Projects page in the same style.

## Decisions

- **One segmented control in the nav, next to the brand mark** (`src/ui/switcher.ts`). It replaces the brand name:
  the switcher *is* the product name, so it is the first thing read on every page and stays in the same spot on
  each. A dark thumb marks the current product, the same ink-on-surface selection as the site's tab lists. There is
  no accent colour of its own. On a click the thumb slides to the new option, then the page opens. Browsers with
  cross-document view transitions carry the slide into the next page. Under reduced motion it just navigates. On
  phones the labels shorten to "Box | Projects".
- **One page per product, a real URL each.** Tingly Box stays at the site root, and every other product sits at
  `<id>/` (`/projects/`). The options are plain links, so a deep link, a new tab and a search engine all work. The
  pages share `src/main.ts` and `src/styles.css`, and each mounts only the parts it has.
- **A registry** (`src/products.ts`): id, name and tagline per product. `vite.config.ts` builds one input per entry,
  and the switcher lists every entry. Adding a product means one entry plus its `<id>/index.html`. The file has no
  imports, so the build, the inline script and the node tests can all read it.
- **Remembered per browser:** a click in the switcher saves the product (`localStorage` `tingly.homepage.product`).
  Only a click counts; opening `/projects/` from a link does not. The root page starts with a small inline script,
  generated from the registry, that opens the remembered product before anything paints.
  - It stays on the root when the URL names a section (`/#start`, as the README's links do).
  - It also stays when the id is unknown or storage throws.
  - Clicking "Tingly Box" saves `box`, so the way back never bounces.
- **Keyboard:** Tab reaches the switcher's links, ←/→ move between them (wrapping), Home/End jump to the ends, and
  Enter opens one. Focus shows with the site's own `:focus-visible` ring.
- **The Projects page reuses the Tingly Box page's sections and classes:**
  - nav;
  - a hero with the install stack, and the project screenshot (`docs/images/7-1-projects.png`) in place of the canvas;
  - the stats strip;
  - four "How it works" step cards;
  - six feature cards;
  - "Follow along from your phone" with the IM logos;
  - Quick start (install, then turn on Workspace);
  - docs links, the closing CTA and the footer.

  The copy describes only what ships (coordinator, threads in their own worktrees, waiting-on-you, PR status,
  workdirs, IM binding, routing through Tingly Box).
- **Tests:** `pnpm test` (`node --test` with type stripping, no new dependency) covers the registry, the site-root
  math under `/tingly-box/`, the neighbour and wrap logic, and the generated redirect script run in a VM.
  `script/ci/checks/homepage-build.sh` runs it before the build.

## Rejected

- One page with the two products as in-page tabs: there would be no URL per product, one long page, and
  section links would clash.
- A product menu (dropdown): it hides the other product behind a click. Two or three products fit in one control.
- Remembering every visit to a product page: a shared `/projects/` link would change where the root opens for good.

## Open questions

- More Projects screenshots (workspace home, a thread) in `docs/images/`. The page uses the two that exist.
- A zh version of the homepage. The site is English only today.
