#!/usr/bin/env node
// One import-path style for frontend/src (`.design/frontend-refactor.md` §5.1):
//   - inside one area (a domain under features/, or one shared folder such as components/,
//     hooks/, layout/; files directly under src/ form their own area) imports are relative:
//     './x', '../x';
//   - across areas they use the '@/' alias: '@/features/<domain>', '@/components/x';
//   - no '.ts' / '.tsx' extension in the specifier, and single quotes.
// Covers static and dynamic imports, `export … from`, side-effect imports and vi.mock /
// vi.importActual paths. Assets ('.svg', '.json', '?raw') keep their extension.
//
//   node scripts/check-import-paths.mjs          report, exit 1 on any hit (runs in pnpm lint)
//   node scripts/check-import-paths.mjs --fix    rewrite the specifiers in place
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const src = path.join(root, 'src');
const fix = process.argv.includes('--fix');

const walk = (dir, out = []) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
        const p = path.join(dir, e.name);
        if (e.isDirectory()) walk(p, out);
        else if (/\.(tsx?|mts)$/.test(e.name) && !e.name.endsWith('.d.ts')) out.push(p);
    }
    return out;
};
const isFile = (p) => fs.existsSync(p) && fs.statSync(p).isFile();
const TS_EXT = ['.ts', '.tsx', '.d.ts'];

// { file, form } where form is 'file' (spec names the module, extension optional) or 'dir'
// (spec names a folder resolved through its index).
const resolveSpec = (importer, spec) => {
    let base;
    if (spec.startsWith('@/')) base = path.join(src, spec.slice(2));
    else if (spec === '.' || spec === '..' || spec.startsWith('./') || spec.startsWith('../')) base = path.resolve(path.dirname(importer), spec);
    else return null;
    if (/[?#]/.test(base)) return null; // query imports (?raw, ?url) stay as written
    if (isFile(base)) return { file: base, form: TS_EXT.some((e) => base.endsWith(e)) ? 'file' : 'asset' };
    for (const e of TS_EXT) if (isFile(base + e)) return { file: base + e, form: 'file' };
    for (const e of ['/index.ts', '/index.tsx']) if (isFile(base + e)) return { file: base + e, form: 'dir' };
    return null;
};

const areaOf = (file) => {
    const rel = path.relative(src, file).split(path.sep);
    if (rel.length === 1) return '<src>';
    if (rel[0] === 'features') return `features/${rel[1]}`;
    return rel[0];
};

const wanted = (importer, r) => {
    let target = r.file;
    if (r.form === 'dir') target = path.dirname(target);
    else if (r.form === 'file') target = target.replace(/(\.d)?\.tsx?$/, '');
    // a file importing its own folder's index reads it as '.', not './index'
    if (areaOf(importer) === areaOf(r.file)) {
        let rel = path.relative(path.dirname(importer), target).split(path.sep).join('/');
        if (rel === '') rel = '.';
        else if (!rel.startsWith('.')) rel = `./${rel}`;
        return rel;
    }
    return `@/${path.relative(src, target).split(path.sep).join('/')}`;
};

const SPEC_RE = /(\bfrom\s*|\bimport\s*\(\s*|^\s*import\s+|\bvi\.(?:mock|doMock|unmock|importActual|importMock)\s*(?:<[^>]*>)?\(\s*)(['"])([^'"\n]+)\2/gm;

const hits = [];
let filesFixed = 0;
for (const file of walk(src)) {
    const text = fs.readFileSync(file, 'utf8');
    let changed = false;
    const out = text.replace(SPEC_RE, (whole, lead, quote, spec, offset) => {
        const r = resolveSpec(file, spec);
        if (!r) return whole;
        const next = r.form === 'asset' ? spec : wanted(file, r);
        if (next === spec && quote === "'") return whole;
        const line = text.slice(0, offset).split('\n').length;
        hits.push(`${path.relative(root, file)}:${line} '${spec}' -> '${next}'`);
        changed = true;
        return `${lead}'${next}'`;
    });
    if (changed && fix) { fs.writeFileSync(file, out); filesFixed++; }
}

if (fix) {
    console.log(`import paths: rewrote ${hits.length} specifier(s) in ${filesFixed} file(s)`);
} else if (hits.length) {
    console.error(hits.slice(0, 50).join('\n'));
    if (hits.length > 50) console.error(`… and ${hits.length - 50} more`);
    console.error(`import paths: ${hits.length} specifier(s) off style; run node scripts/check-import-paths.mjs --fix (.design/frontend-refactor.md §5.1)`);
    process.exit(1);
} else {
    console.log('import paths: ok');
}
