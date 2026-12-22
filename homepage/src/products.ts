/**
 * The products and languages the homepage switches between
 * (.design/homepage-switcher.md).
 *
 * Every page is one product in one language, at `<language prefix><product path>`:
 * `/` (Tingly Box, English), `/projects/`, `/design/`, `/zh/`, `/zh/projects/`, `/zh/design/`. Adding a
 * product or a language is one entry here plus its pages; vite.config.ts
 * builds every combination, and the switchers in the nav list every entry.
 *
 * No imports: vite.config.ts, the inline redirect and the node tests all read
 * this file.
 */
export interface Product {
  /** Stable id: the remembered choice, and the page's folder (`<id>/`) unless it is the default. */
  id: string;
  /** Name in the switcher, the same in every language. */
  name: string;
  /** One line per language: the switcher option's tooltip. */
  tagline: Record<string, string>;
}

export interface Lang {
  /** Primary language subtag: the remembered choice, the folder (`<id>/`) unless it is the default, and what a browser language is matched on. */
  id: string;
  /** Short label in the switcher. */
  label: string;
  /** Full name, in the language itself: the option's accessible name. */
  name: string;
  /** `<html lang>` of its pages. */
  htmlLang: string;
}

export const PRODUCTS: readonly Product[] = [
  { id: 'box', name: 'Tingly Box', tagline: { en: 'AI gateway for agents and teams', zh: '面向智能体和团队的 AI 网关' } },
  { id: 'projects', name: 'Tingly Projects', tagline: { en: 'A coordinator that runs Claude Code threads for you', zh: '由协调者替你调度 Claude Code 线程' } },
  { id: 'design', name: 'Tingly Design', tagline: { en: 'Canvases, slides and docs you edit by hand or with an agent', zh: '画板、幻灯片与文档，手动编辑或交给智能体' } },
];

export const LANGS: readonly Lang[] = [
  { id: 'en', label: 'EN', name: 'English', htmlLang: 'en' },
  { id: 'zh', label: '中文', name: '简体中文', htmlLang: 'zh-CN' },
];

/** The product at the root of each language; the others live at `<id>/`. */
export const DEFAULT_PRODUCT = PRODUCTS[0];
/** The language at the site root; the others live under `<id>/`. */
export const DEFAULT_LANG = LANGS[0];

/** localStorage keys of the last product and language picked. */
export const CHOICE_KEY = 'tingly.homepage.product';
export const LANG_KEY = 'tingly.homepage.lang';

/** A product's folder within a language: '' for the default, `<id>/` for the others. */
export function productPath(p: Product): string {
  return p.id === DEFAULT_PRODUCT.id ? '' : `${p.id}/`;
}

/** A language's folder: '' for the default, `<id>/` for the others. */
export function langPath(l: Lang): string {
  return l.id === DEFAULT_LANG.id ? '' : `${l.id}/`;
}

/** Where the page of `p` in `l` is, relative to the site root. */
export function pagePath(p: Product, l: Lang): string {
  return langPath(l) + productPath(p);
}

/** The language of a page, from its `<html lang>`. */
export function langOf(htmlLang: string, langs: readonly Lang[] = LANGS): Lang {
  const primary = htmlLang.toLowerCase().split('-')[0];
  return langs.find((l) => l.id === primary) ?? DEFAULT_LANG;
}

/**
 * The site root, from the URL of a page: GitHub Pages serves the site under
 * /tingly-box/, a custom domain or a local preview under /.
 */
export function siteRoot(pathname: string, p: Product, l: Lang): string {
  const dir = pathname.replace(/index\.html$/, '').replace(/\/?$/, '/');
  const own = pagePath(p, l);
  return own && dir.endsWith(`/${own}`) ? dir.slice(0, dir.length - own.length) : dir;
}

/** The first site language among the browser's preferred ones (`navigator.languages`), if any. */
export function browserLang(preferred: readonly string[], langs: readonly Lang[] = LANGS): Lang | undefined {
  for (const tag of preferred) {
    const l = langs.find((x) => x.id === tag.toLowerCase().split('-')[0]);
    if (l) return l;
  }
  return undefined;
}

/**
 * Where the site root sends a visitor: the product picked last (else the
 * default) in the language picked last (else the browser's, else the
 * default); null to stay on the root.
 */
export function redirectFor(
  stored: { product: string | null; lang: string | null },
  preferred: readonly string[] = [],
  products: readonly Product[] = PRODUCTS,
  langs: readonly Lang[] = LANGS,
): string | null {
  const p = products.find((x) => x.id === stored.product) ?? DEFAULT_PRODUCT;
  const l = langs.find((x) => x.id === stored.lang) ?? browserLang(preferred, langs) ?? DEFAULT_LANG;
  return pagePath(p, l) || null;
}

/**
 * The site root's first script (inlined by vite.config.ts): redirectFor in
 * plain ES5, run before anything paints. A link to a section (`#…`) stays on
 * the root, and so does anything the script cannot read. The node tests check
 * it gives the same answer as redirectFor.
 */
export function redirectScript(products: readonly Product[] = PRODUCTS, langs: readonly Lang[] = LANGS): string {
  const data = {
    p: Object.fromEntries(products.map((p) => [p.id, productPath(p)])),
    l: Object.fromEntries(langs.map((l) => [l.id, langPath(l)])),
  };
  return '(function(){try{if(location.hash)return;'
    + `var d=${JSON.stringify(data)},s=window.localStorage,n=window.navigator||{};`
    + `var p=d.p[s.getItem(${JSON.stringify(CHOICE_KEY)})];if(p===undefined)p="";`
    + `var l=d.l[s.getItem(${JSON.stringify(LANG_KEY)})];`
    + 'if(l===undefined){l="";var b=n.languages||[n.language||""];'
    + 'for(var i=0;i<b.length;i++){var m=d.l[String(b[i]).toLowerCase().split("-")[0]];if(m!==undefined){l=m;break}}}'
    + 'if(l+p)location.replace(l+p+location.search)}catch(e){}})();';
}

/** The item `step` places away from `id` in `list`, wrapping around (arrow keys in a switcher). */
export function neighbour<T extends { id: string }>(list: readonly T[], id: string, step: number): T {
  const at = Math.max(0, list.findIndex((x) => x.id === id));
  return list[(at + step + list.length * 2) % list.length];
}
