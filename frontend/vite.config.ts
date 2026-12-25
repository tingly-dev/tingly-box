import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';
import { visualizer } from 'rollup-plugin-visualizer';
import { execSync } from 'node:child_process';
import path from 'path';
import { createRequire } from 'node:module';
import { readFileSync, readdirSync } from 'node:fs';
import type { Plugin } from 'vite';

import { readGitDevVersion } from './src/utils/devVersion.ts';

function designSandbox(): Plugin {
    const dir = path.dirname(createRequire(import.meta.url).resolve('@tingly-dev/tingly-design/sandbox/embed.html'));
    const assets = readdirSync(dir).filter(file => /\.(js|html)$/.test(file));
    return {
        name: 'design-sandbox',
        generateBundle() {
            for (const file of assets) this.emitFile({ type: 'asset', fileName: `assets/design/sandbox/${file}`, source: readFileSync(path.join(dir, file)) });
        },
        configureServer(server) {
            server.middlewares.use('/assets/design/sandbox', (req, res, next) => {
                const file = req.url?.split('?')[0].slice(1);
                if (!file || !assets.includes(file)) return next();
                res.setHeader('Content-Type', file.endsWith('.js') ? 'text/javascript' : 'text/html');
                res.end(readFileSync(path.join(dir, file)));
            });
        },
    };
}

// Vite configuration for the web UI (embedded in the binary) and the Wails
// desktop build (Taskfile.wails.yml), which uses it too.
export default defineConfig(({ mode, command }) => {
    // Check if we should use mock data. Read from the mode's .env file
    // (`.env.mock` sets USE_MOCK=true) via loadEnv so it works on any shell —
    // a `USE_MOCK=true vite ...` prefix is POSIX-only and breaks on Windows.
    // A real `USE_MOCK` env var still overrides it (loadEnv merges process.env).
    const env = loadEnv(mode, process.cwd(), '');
    const useMock = env.USE_MOCK === 'true';
    console.log("use mock", useMock)

    // Stamp the current commit into dev builds so the UI shows "dev-a1b2c3d"
    // (or "dev-a1b2c3d-dirty") instead of a bare "dev". Computed once when the
    // dev server starts / a dev build runs — restart the dev server after
    // committing to pick up the new hash. A production build must not change
    // the release version display, so it gets an empty value.
    const isProductionBuild = command === 'build' && mode === 'production';
    const devVersion = isProductionBuild
        ? ''
        : readGitDevVersion((cmd) =>
              execSync(cmd, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }));

    return {
        plugins: [
            react(),
            designSandbox(),
            // Bundle analyzer - only in analyze mode for development
            // Run with: pnpm build -- --mode analyze
            mode === 'analyze' && visualizer({
                open: true,
                gzipSize: true,
                brotliSize: true,
                filename: 'dist/stats.html',
            }),
        ].filter(Boolean),
        define: {
            // Make USE_MOCK available to the app
            'import.meta.env.VITE_USE_MOCK': JSON.stringify(useMock ? 'true' : 'false'),
            // The dev build's short commit (see src/utils/devVersion.ts).
            'import.meta.env.VITE_DEV_VERSION': JSON.stringify(devVersion),
        },
        resolve: {
            alias: {
                '@': path.resolve(import.meta.dirname, './src'),
                // The Projects package's own modules (tests mock them by path)
                // and the provider catalog the mocks read, without ../../.. chains.
                '@projects': path.resolve(import.meta.dirname, './packages/projects/src'),
                '@catalog': path.resolve(import.meta.dirname, '../internal/catalog'),
            }
        },
        server: {
            proxy: useMock ? {} : {
                '/api/v1/projects/events': { target: 'http://localhost:12580', ws: true },
                '/api/': {
                    target: 'http://localhost:12580',
                    changeOrigin: true,
                    secure: false,
                },
                '/tingly/': {
                    target: 'http://localhost:12580',
                    changeOrigin: true,
                    secure: false,
                }
            },
            port: 3000
        },
        // Memory optimization for build process
        optimizeDeps: {
            // Pre-bundle large dependencies to reduce build memory.
            // @mui/icons-material is NOT listed: the app only ever imports it as
            // a type (see components/icons/tablerMui.tsx), so it's a devDependency
            // with no runtime module to pre-bundle.
            include: [
                'react',
                'react-dom',
                '@mui/material',
            ],
        },
        build: {
            rollupOptions: {
                output: {
                    // Routes are lazy-loaded (routes/appRoutes.tsx), so the bundler
                    // already splits each page into its own chunk at the import()
                    // boundary and shares code between pages where they overlap.
                    //
                    // The code every page needs (`$initial`: the entry's static
                    // import graph) is grouped into two files instead of the ~50
                    // small shared chunks automatic splitting made of it: each
                    // file is a round trip, and on a slow link (400 ms RTT,
                    // HTTP/1.1's six connections) fifty of them cost seconds
                    // before the first paint. `vendor` (React, MUI, router,
                    // i18next, emotion) changes only when a dependency does, so it
                    // stays cached across releases; `app` is the rest of the
                    // shell (layout, contexts, services, English strings).
                    //
                    // Only modules the entry reaches are grouped. A library used
                    // only by lazy pages (recharts on the dashboard, markdown and
                    // highlighting in the thread view, MUI components no shell
                    // part uses) stays in automatic chunks fetched with those
                    // pages. Naming such a library in a group without `$initial`
                    // would put it in the first-visit set (it once did with a
                    // "recharts-vendor" chunk, ~850 KB on every page load).
                    // Verify with `pnpm build` + dist/index.html: its script and
                    // modulepreload list is what every first visit downloads.
                    codeSplitting: {
                        groups: [
                            { name: 'vendor', tags: ['$initial'], test: /node_modules/, priority: 2 },
                            { name: 'app', tags: ['$initial'], priority: 1 },
                        ],
                    },
                },
                maxParallelFileOps: 4,
            },
            chunkSizeWarningLimit: 500,
            // Brand logos (@lobehub/icons-static-svg and src/assets/icons, via
            // components/BrandIcons) stay files rather than data URIs.
            // BrandIcons is eager (the nav shows a few logos), so inlining put
            // every logo it knows, ~150 KB, into the first-visit JS; as files
            // only the logos on screen are fetched, after the page renders,
            // and they cache across releases.
            assetsInlineLimit: (file: string) => (/@lobehub\/icons-static-svg|\/src\/assets\/icons\//.test(file) ? false : undefined),
            // Disable sourcemap in production to reduce memory and output size
            sourcemap: mode !== 'production',
            // 'swc' is not a value Vite/Rolldown recognizes for build.minify
            // (valid: true | false | 'oxc' | 'terser' | 'esbuild') — it was
            // silently falling through to unminified output. 'oxc' is
            // Rolldown-Vite's native minifier (same as the `true` default).
            minify: 'oxc',
        },
    }
})