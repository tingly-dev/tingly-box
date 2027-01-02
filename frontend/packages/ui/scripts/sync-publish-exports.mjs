// Derives `publishConfig.exports` (dist + types) from `exports` (src), so the
// two maps cannot drift. `node scripts/sync-publish-exports.mjs` rewrites
// package.json; with `--check` it only fails when they differ (used by the test).
import { readFileSync, writeFileSync } from 'node:fs';

const file = new URL('../package.json', import.meta.url);
const pkg = JSON.parse(readFileSync(file, 'utf8'));

export const derive = (exports) =>
    Object.fromEntries(
        Object.entries(exports).map(([key, src]) => {
            const js = src.replace(/^\.\/src\//, './dist/').replace(/\.tsx?$/, '.js');
            return [key, { types: js.replace(/\.js$/, '.d.ts'), import: js }];
        }),
    );

const base = { access: 'public', main: './dist/index.js', types: './dist/index.d.ts' };
const wanted = { ...base, exports: derive(pkg.exports) };

if (process.argv.includes('--check')) {
    if (JSON.stringify(pkg.publishConfig) !== JSON.stringify(wanted)) {
        console.error('publishConfig is out of date: run `node scripts/sync-publish-exports.mjs`');
        process.exit(1);
    }
} else {
    pkg.publishConfig = wanted;
    writeFileSync(file, JSON.stringify(pkg, null, 2) + '\n');
}
