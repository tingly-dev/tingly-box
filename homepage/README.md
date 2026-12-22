# Homepage (GitHub Pages)

Vite + TypeScript, no framework. `.github/workflows/homepage.yml` builds it and
deploys `dist/` to GitHub Pages on pushes to `main` (PRs only build).

```bash
task homepage          # dev server with hot reload   (or: cd homepage && pnpm dev)
task homepage:build    # production build → homepage/dist
pnpm test              # node --test: registry, root redirect, Projects hero story and routing
```

The nav's two switchers move between products and languages (`/`, `/projects/`,
`/design/`, `/zh/`, `/zh/projects/`, `/zh/design/`). The site root opens the last product and language picked
in this browser (else the browser's language), unless the URL names a section
(`/#start`). Decisions: `.design/homepage-switcher.md`.

## Layout

| Path | What it is |
| --- | --- |
| `index.html` | Tingly Box page (the site root): content and section markup |
| `projects/index.html` | Tingly Projects page (`/projects/`), same sections and styles |
| `design/index.html` | Tingly Design page (`/design/`), same sections and styles; its screenshots are `docs/images/8-*-design-*.png` |
| `zh/index.html`, `zh/projects/index.html`, `zh/design/index.html` | The same three pages in Chinese, written by hand — **change both languages together** |
| `src/products.ts` | **The products and languages the nav switchers list** — add an entry and its pages; `vite.config.ts` builds every product × language |
| `src/hero/beats.ts`, `layout.ts`, `graph.ts` | Projects hero: a top-to-bottom icon diagram (you · bots · Tingly Box · thread matrix · GitHub/knowledge/sandbox/file system) on orthogonal buses. **Edit `beats.ts` to change the story** and `layout.ts` to move nodes or routes; tests check that no line crosses a tile. |
| `src/hero/design.ts`, `samples.ts` | Design hero: a request types itself, a message reaches one of the six kinds, and a large moving sample of that kind pops up |
| `src/ui/i18n.ts` | `tr({ en, zh })` for the few strings scripts put on the page |
| `src/styles.css` | Styles and colour tokens (light + dark); `--hero-*` tokens also drive the canvas |
| `src/data/brands.ts` | Agents, providers and IM channels shown on the page — **edit this to add or hide a brand** |
| `src/hero/` | Hero canvas: icons assemble into the Tingly Box "T" (`shape.ts` is the T as ASCII art), fold back into the icon, repeat |
| `src/flow/stage.ts` | Sticky, scroll-driven "How it works" stage |
| `src/ui/` | Product and language switchers, tabs, copy buttons, logo lists, reveal-on-scroll |

- Provider / agent logos come from `@lobehub/icons-static-svg` (same package as the app); IM and editor icons are imported from `frontend/src/assets/icons` via the `@app-assets` alias.
- Screenshots are referenced from `raw.githubusercontent.com/.../main/docs/images/`, so updating `docs/images` updates the site without a rebuild.
- Only list integrations that ship. Slack and Discord are intentionally left out until they do.
