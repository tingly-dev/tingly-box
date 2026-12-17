// Library build for publishing: ESM, one file per source module (so deep
// imports like `@tingly/ui/theme/status` and tree-shaking keep working).
// Declarations come from `tsc -p tsconfig.build.json`.
import { defineConfig } from 'vite';
import { globSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const entries = Object.fromEntries(
    globSync('src/**/*.{ts,tsx}', { exclude: (f) => /\.test\.tsx?$/.test(String(f)) })
        .map((f) => [f.replace(/^src\//, '').replace(/\.tsx?$/, ''), fileURLToPath(new URL(f, import.meta.url))]),
);

export default defineConfig({
    build: {
        lib: { entry: entries, formats: ['es'] },
        outDir: 'dist',
        emptyOutDir: true,
        minify: false,
        sourcemap: true,
        rollupOptions: {
            external: [/^react($|\/)/, /^@mui\//, /^@tabler\//, 'react/jsx-runtime'],
            output: { preserveModules: true, preserveModulesRoot: 'src', entryFileNames: '[name].js' },
        },
    },
});
