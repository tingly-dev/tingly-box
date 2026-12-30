import { fileURLToPath, URL } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import { LANGS, PRODUCTS, pagePath, redirectScript } from './src/products';

const page = (path: string) => fileURLToPath(new URL(`${path}index.html`, import.meta.url));

// The site root's first script opens the product and language picked last (src/products.ts).
const productRedirect = (): Plugin => ({
  name: 'product-redirect',
  transformIndexHtml: {
    order: 'pre',
    handler: (html) => html.replace('/* product-redirect */', redirectScript()),
  },
});

// GitHub Pages serves the site from /tingly-box/; relative asset URLs keep the
// build portable (custom domain, local preview) without hard-coding that base.
export default defineConfig({
  base: './',
  plugins: [productRedirect()],
  build: {
    // One page per product and language: /, /projects/, /design/, then the same under /zh/.
    rolldownOptions: {
      input: Object.fromEntries(LANGS.flatMap((l) => PRODUCTS.map((p) => [`${l.id}-${p.id}`, page(pagePath(p, l))]))),
    },
  },
  resolve: {
    alias: {
      // Reuse the app's own IM / editor icons instead of copying them.
      '@app-assets': fileURLToPath(new URL('../frontend/src/assets', import.meta.url)),
    },
  },
  server: {
    fs: { allow: ['..'] },
  },
});
