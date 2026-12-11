/**
 * The products the homepage switches between (.design/homepage-switcher.md).
 *
 * Adding a product is one entry here plus its page at `<id>/index.html`:
 * vite.config.ts builds every page listed, the switcher in the nav lists
 * every product, and `/` remembers which one the visitor picked last.
 *
 * No imports: vite.config.ts, the inline redirect in index.html and the
 * node tests all read this file.
 */
export interface Product {
  /** Stable id: the remembered choice, and the page's folder (`<id>/`) unless it is the default. */
  id: string;
  /** Name in the switcher. */
  name: string;
  /** Short line for the switcher's tooltip and the page's own eyebrow. */
  tagline: string;
}

export const PRODUCTS: readonly Product[] = [
  { id: 'box', name: 'Tingly Box', tagline: 'AI gateway for agents and teams' },
  { id: 'projects', name: 'Tingly Projects', tagline: 'A coordinator that runs Claude Code threads for you' },
];

/** The product at the site root (`/`); the others live at `<id>/`. */
export const DEFAULT_PRODUCT = PRODUCTS[0];

/** localStorage key of the last product picked. */
export const CHOICE_KEY = 'tingly.homepage.product';

/** Where a product's page is, relative to the site root: '' for the default, `<id>/` for the others. */
export function productPath(p: Product): string {
  return p.id === DEFAULT_PRODUCT.id ? '' : `${p.id}/`;
}

/**
 * The site root, from the URL of a product's page: GitHub Pages serves the
 * site under /tingly-box/, a custom domain or a local preview under /.
 */
export function siteRoot(pathname: string, current: Product): string {
  const dir = pathname.replace(/index\.html$/, '').replace(/\/?$/, '/');
  const own = productPath(current);
  return own && dir.endsWith(`/${own}`) ? dir.slice(0, dir.length - own.length) : dir;
}

/**
 * Where the root page should send a visitor: the product they picked last,
 * or null to stay (nothing picked, the default picked, or a product that no
 * longer exists).
 */
export function redirectFor(stored: string | null, products: readonly Product[] = PRODUCTS): string | null {
  const p = products.find((x) => x.id === stored);
  return p && p.id !== DEFAULT_PRODUCT.id ? productPath(p) : null;
}

/**
 * The root page's first script (inlined by vite.config.ts): open the product
 * picked last, before anything paints. A link to a section (`#…`) stays on
 * the root, and so does anything the script cannot read.
 */
export function redirectScript(products: readonly Product[] = PRODUCTS): string {
  const paths = Object.fromEntries(products.flatMap((p) => {
    const to = redirectFor(p.id, products);
    return to ? [[p.id, to]] : [];
  }));
  return `(function(){try{if(location.hash)return;var to=${JSON.stringify(paths)}[localStorage.getItem(${JSON.stringify(CHOICE_KEY)})];if(to)location.replace(to+location.search)}catch(e){}})();`;
}

/** The product `step` places away from `id`, wrapping around (arrow keys in the switcher). */
export function neighbour(id: string, step: number, products: readonly Product[] = PRODUCTS): Product {
  const at = Math.max(0, products.findIndex((p) => p.id === id));
  return products[(at + step + products.length * 2) % products.length];
}
