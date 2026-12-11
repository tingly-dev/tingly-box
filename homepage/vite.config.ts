import { fileURLToPath, URL } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import { PRODUCTS, productPath, redirectScript } from './src/products';

const page = (path: string) => fileURLToPath(new URL(`${path}index.html`, import.meta.url));

// The root page's first script opens the product picked last (src/products.ts).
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
    // One page per product: the default at the root, the others at <id>/.
    rolldownOptions: {
      input: Object.fromEntries(PRODUCTS.map((p) => [p.id, page(productPath(p))])),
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
