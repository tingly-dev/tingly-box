# Homepage (GitHub Pages)

Vite + TypeScript, no framework. `.github/workflows/homepage.yml` builds it and
deploys `dist/` to GitHub Pages on pushes to `main` (PRs only build).

```bash
task homepage          # dev server with hot reload   (or: cd homepage && pnpm dev)
task homepage:build    # production build → homepage/dist
pnpm test              # node --test: product registry and the root redirect
```

The nav's switcher moves between the product pages. The root remembers the last
pick per browser (`localStorage` `tingly.homepage.product`) and opens it, unless
the URL names a section (`/#start`). Decisions: `.design/homepage-switcher.md`.

## Layout

| Path | What it is |
| --- | --- |
| `index.html` | Tingly Box page (the site root): content and section markup |
| `projects/index.html` | Tingly Projects page (`/projects/`), same sections and styles |
| `src/products.ts` | **The products the nav switcher lists** — add an entry and an `<id>/index.html` to add a product page; `vite.config.ts` builds every page listed |
| `src/styles.css` | Styles and colour tokens (light + dark); `--hero-*` tokens also drive the canvas |
| `src/data/brands.ts` | Agents, providers and IM channels shown on the page — **edit this to add or hide a brand** |
| `src/hero/` | Hero canvas: icons assemble into the Tingly Box "T" (`shape.ts` is the T as ASCII art), fold back into the icon, repeat |
| `src/flow/stage.ts` | Sticky, scroll-driven "How it works" stage |
| `src/ui/` | Product switcher, tabs, copy buttons, logo lists, reveal-on-scroll |

- Provider / agent logos come from `@lobehub/icons-static-svg` (same package as the app); IM and editor icons are imported from `frontend/src/assets/icons` via the `@app-assets` alias.
- Screenshots are referenced from `raw.githubusercontent.com/.../main/docs/images/`, so updating `docs/images` updates the site without a rebuild.
- Only list integrations that ship. Slack and Discord are intentionally left out until they do.
