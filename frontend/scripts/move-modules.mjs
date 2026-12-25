#!/usr/bin/env node
// Move files or folders inside frontend/src and rewrite every import that points at them.
//
//   node scripts/move-modules.mjs [--dry-run] <from>:<to> [<from>:<to> ...]
//
// Paths are relative to frontend/. A folder moves with everything in it. Import specifiers in
// src/ (static, dynamic, side-effect, vi.mock / vi.importActual) are rewritten only where the
// importer or the target moved, in the style scripts/check-import-paths.mjs checks: relative
// inside one area, '@/…' across areas. Unchanged imports are left byte-for-byte. Moves use `git mv` so
// history follows. Docs and config that mention moved paths are not touched; grep for them.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const src = path.join(root, 'src');
const args = process.argv.slice(2);
const dryRun = args.includes('--dry-run');
const pairs = args.filter((a) => !a.startsWith('--')).map((a) => {
    const [from, to] = a.split(':');
    if (!from || !to) throw new Error(`bad mapping: ${a}`);
    return [path.resolve(root, from), path.resolve(root, to)];
});
if (pairs.length === 0) {
    console.error('usage: move-modules.mjs [--dry-run] <from>:<to> ...');
    process.exit(2);
}

const walk = (dir, out = []) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
        const p = path.join(dir, e.name);
        if (e.isDirectory()) walk(p, out);
        else out.push(p);
    }
    return out;
};

// old absolute path -> new absolute path, for every moved file
const moved = new Map();
for (const [from, to] of pairs) {
    if (!fs.existsSync(from)) throw new Error(`missing: ${from}`);
    if (fs.existsSync(to)) throw new Error(`target exists: ${to}`);
    if (fs.statSync(from).isDirectory()) {
        for (const f of walk(from)) moved.set(f, path.join(to, path.relative(from, f)));
    } else {
        moved.set(from, to);
    }
}
const newPath = (p) => moved.get(p) ?? p;

const CODE = /\.(tsx?|mts|cts|jsx?|mjs)$/;
const RESOLVE_EXT = ['', '.ts', '.tsx', '.d.ts', '.js', '.jsx', '/index.ts', '/index.tsx', '/index.js'];
const isFile = (p) => fs.existsSync(p) && fs.statSync(p).isFile();

// Resolve a specifier against the OLD layout. Returns { file, suffix } where suffix is the part
// of the resolved path the specifier left implicit ('' | '.tsx' | '/index.ts' …).
const resolveSpec = (importer, spec) => {
    let base;
    if (spec.startsWith('@/')) base = path.join(src, spec.slice(2));
    else if (spec.startsWith('./') || spec.startsWith('../') || spec === '.' || spec === '..') base = path.resolve(path.dirname(importer), spec);
    else return null;
    const q = base.search(/[?#]/);
    const query = q >= 0 ? base.slice(q) : '';
    if (q >= 0) base = base.slice(0, q);
    for (const ext of RESOLVE_EXT) {
        if (isFile(base + ext)) return { file: base + ext, suffix: ext, query };
    }
    return null;
};

// Same style as scripts/check-import-paths.mjs: relative inside one area (a features/<domain>
// or one shared folder), '@/' across areas, no .ts/.tsx extension.
const areaOf = (file) => {
    const rel = path.relative(src, file).split(path.sep);
    if (rel[0] === '..' ) return '<outside>';
    if (rel.length === 1) return '<src>';
    return rel[0] === 'features' ? `features/${rel[1]}` : rel[0];
};
const formatSpec = (importerNew, targetNew, suffix, query) => {
    let target = targetNew;
    if (suffix && target.endsWith(suffix)) target = target.slice(0, -suffix.length);
    target = target.replace(/(\.d)?\.tsx?$/, '');
    if (areaOf(importerNew) === areaOf(targetNew) || areaOf(targetNew) === '<outside>') {
        let rel = path.relative(path.dirname(importerNew), target).split(path.sep).join('/');
        if (rel === '') rel = '.';
        else if (!rel.startsWith('.')) rel = `./${rel}`;
        return `${rel}${query}`;
    }
    return `@/${path.relative(src, target).split(path.sep).join('/')}${query}`;
};

const SPEC_RE = /(\bfrom\s*|\bimport\s*\(\s*|\bimport\s+|\bvi\.(?:mock|doMock|unmock|importActual|importMock)\s*(?:<[^>]*>)?\(\s*|\brequire\s*\(\s*)(['"])([^'"\n]+)\2/g;

const changes = [];
for (const file of walk(src)) {
    if (!CODE.test(file)) continue;
    const text = fs.readFileSync(file, 'utf8');
    const importerNew = newPath(file);
    let edits = 0;
    const out = text.replace(SPEC_RE, (whole, lead, quote, spec) => {
        const r = resolveSpec(file, spec);
        if (!r) return whole;
        const targetNew = newPath(r.file);
        if (targetNew === r.file && importerNew === file) return whole;
        const next = formatSpec(importerNew, targetNew, r.suffix, r.query);
        if (next === spec) return whole;
        edits++;
        return `${lead}${quote}${next}${quote}`;
    });
    if (edits) changes.push({ file, out, edits });
}

const rel = (p) => path.relative(root, p);
for (const [from, to] of pairs) console.log(`move ${rel(from)} -> ${rel(to)}`);
for (const c of changes) console.log(`  rewrite ${rel(c.file)} (${c.edits})`);
console.log(`${moved.size} files moved, ${changes.reduce((n, c) => n + c.edits, 0)} specifiers in ${changes.length} files`);
if (dryRun) process.exit(0);

// write rewritten content in place first, then git mv (content follows the file)
for (const c of changes) fs.writeFileSync(c.file, c.out);
for (const [from, to] of pairs) {
    fs.mkdirSync(path.dirname(to), { recursive: true });
    execFileSync('git', ['mv', from, to], { cwd: root, stdio: 'inherit' });
}
