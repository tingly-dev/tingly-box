#!/usr/bin/env node
// One import-path style for frontend/src (`.design/frontend-refactor.md` §5.1):
//   - inside one area (a domain under features/, or one shared folder such as components/,
//     hooks/, layout/; files directly under src/ form their own area) imports are relative:
//     './x', '../x';
//   - across areas they use the '@/' alias: '@/features/<domain>', '@/components/x';
//   - no '.ts' / '.tsx' extension in the specifier, and single quotes.
// The workspace packages (frontend/packages/<name>/src, `@tingly/<name>`) follow the same
// style, plus their boundaries:
//   - inside a package imports are relative, never its own package name;
//   - another package is imported by name ('@tingly/ui/theme/radius'), through a subpath its
//     package.json `exports` lists; never by a relative path into it, and a package never
//     imports the host app ('@/');
//   - the host app reaches into Projects internals ('@projects/…') only from tests.
// Covers static and dynamic imports, `export … from`, side-effect imports and vi.mock /
// vi.importActual paths. Assets ('.svg', '.json', '?raw') keep their extension.
//
//   node scripts/check-import-paths.mjs          report, exit 1 on any hit (runs in pnpm lint)
//   node scripts/check-import-paths.mjs --fix    rewrite the specifiers in place
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const src = path.join(root, 'src');
const pkgsDir = path.join(root, 'packages');
const fix = process.argv.includes('--fix');

// workspace packages: name, src folder, and the files their `exports` map reaches
const packages = fs.readdirSync(pkgsDir, { withFileTypes: true }).filter((e) => e.isDirectory() && fs.existsSync(path.join(pkgsDir, e.name, 'package.json'))).map((e) => {
    const dir = path.join(pkgsDir, e.name);
    const json = JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8'));
    return { name: json.name, dir, src: path.join(dir, 'src'), exports: json.exports ?? {} };
});
const pkgOfFile = (file) => packages.find((p) => file.startsWith(p.src + path.sep));
// resolve '@tingly/<pkg>/<sub>' through the exports map: { file } or { error }
const resolvePkgSpec = (spec) => {
    const p = packages.find((x) => spec === x.name || spec.startsWith(x.name + '/'));
    if (!p) return null;
    const sub = '.' + spec.slice(p.name.length);
    for (const [key, target] of Object.entries(p.exports)) {
        if (key === sub) return { pkg: p, file: path.resolve(p.dir, target) };
        if (key.includes('*')) {
            const [pre, post] = key.split('*');
            if (sub.startsWith(pre) && sub.endsWith(post) && sub.length >= pre.length + post.length) {
                const mid = sub.slice(pre.length, sub.length - post.length);
                return { pkg: p, file: path.resolve(p.dir, target.replace('*', mid)) };
            }
        }
    }
    return { pkg: p, error: `'${spec}' is not in ${p.name}'s package.json exports` };
};
// the export subpath that reaches a file, if any
const exportSpecFor = (p, file) => {
    for (const [key, target] of Object.entries(p.exports)) {
        const t = path.resolve(p.dir, target);
        if (!key.includes('*')) { if (t === file) return p.name + key.slice(1); continue; }
        const [tp, tq] = t.split('*');
        if (file.startsWith(tp) && file.endsWith(tq)) {
            const mid = file.slice(tp.length, file.length - tq.length);
            if (!mid.includes('/') || key.endsWith('/*')) return p.name + key.slice(1).replace('*', mid);
        }
    }
    return null;
};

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

// inside a package: relative resolution only, always relative style
const resolveRel = (importer, spec) => (spec === '.' || spec === '..' || spec.startsWith('./') || spec.startsWith('../')) ? resolveSpec(importer, spec) : null;
const wantedIn = (importer, r) => {
    let target = r.file;
    if (r.form === 'dir' || /\/index\.tsx?$/.test(target)) target = path.dirname(target); // a folder's index reads as the folder
    else if (r.form === 'file') target = target.replace(/(\.d)?\.tsx?$/, '');
    let rel = path.relative(path.dirname(importer), target).split(path.sep).join('/');
    if (rel === '') rel = '.';
    else if (!rel.startsWith('.')) rel = `./${rel}`;
    return rel;
};

const SPEC_RE = /(\bfrom\s*|\bimport\s*\(\s*|^\s*import\s+|\bvi\.(?:mock|doMock|unmock|importActual|importMock)\s*(?:<[^>]*>)?\(\s*)(['"])([^'"\n]+)\2/gm;

const hits = [];
let filesFixed = 0;
const isTest = (f) => /\.test\.tsx?$/.test(f) || f.includes(`${path.sep}test${path.sep}`);
const report = (file, text, offset, msg) => hits.push(`${path.relative(root, file)}:${text.slice(0, offset).split('\n').length} ${msg}`);
// package files: relative inside, package names across
const checkPackageSpec = (file, own, text, spec, offset) => {
    if (spec.startsWith('@/') || spec.startsWith('@projects/')) { report(file, text, offset, `'${spec}': a package does not import the host app's aliases`); return spec; }
    if (spec.startsWith('.')) {
        const target = path.resolve(path.dirname(file), spec);
        const other = packages.find((p) => p !== own && (target === p.dir || target.startsWith(p.dir + path.sep)));
        if (other) {
            const r = resolveSpec(file, spec);
            const named = r && exportSpecFor(other, r.file);
            report(file, text, offset, `'${spec}' reaches into ${other.name}; import it by name${named ? ` ('${named}')` : ' through its exports'}`);
            return named ?? spec;
        }
        return null; // style handled below
    }
    const pr = resolvePkgSpec(spec);
    if (!pr) return spec;
    if (pr.pkg === own) {
        // own package by name: rewrite relative
        if (pr.error) { report(file, text, offset, pr.error); return spec; }
        const r = resolveSpec(file, path.relative(path.dirname(file), pr.file).split(path.sep).join('/').replace(/^(?!\.)/, './'));
        const next = r ? wantedIn(file, r) : spec;
        report(file, text, offset, `'${spec}' -> '${next}' (inside ${own.name}, imports are relative)`);
        return next;
    }
    if (pr.error) report(file, text, offset, pr.error);
    return spec;
};
for (const file of [...walk(src), ...packages.flatMap((p) => walk(p.src))]) {
    const own = pkgOfFile(file);
    const raw = fs.readFileSync(file, 'utf8');
    // comments are blanked (same length) so an example in a doc comment is not an import
    const text = raw.replace(/("(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`)|\/\*[\s\S]*?\*\/|\/\/[^\n]*/g, (m, str) => str ?? m.replace(/[^\n]/g, ' '));
    const edits = []; // [offset, length, replacement] on the raw text
    const edit = (whole, lead, spec, offset) => edits.push([offset, whole.length, `${lead}'${spec}'`]);
    for (const m of text.matchAll(SPEC_RE)) {
        const [whole, lead, quote, spec] = m;
        const offset = m.index;
        if (own) {
            const handled = checkPackageSpec(file, own, text, spec, offset);
            if (handled !== null) {
                if (handled !== spec || quote !== "'") edit(whole, lead, handled, offset);
                continue;
            }
        } else {
            if (spec.startsWith('@projects/') && !isTest(file)) report(file, text, offset, `'${spec}': Projects internals are for tests; use an export of @tingly/projects`);
            const pr = resolvePkgSpec(spec);
            if (pr?.error) report(file, text, offset, pr.error);
        }
        const r = own ? resolveRel(file, spec) : resolveSpec(file, spec);
        if (!r) continue;
        const next = r.form === 'asset' ? spec : (own ? wantedIn(file, r) : wanted(file, r));
        if (next === spec && quote === "'") continue;
        report(file, text, offset, `'${spec}' -> '${next}'`);
        edit(whole, lead, next, offset);
    }
    if (edits.length && fix) {
        let out = raw;
        for (const [o, len, rep] of edits.sort((x, y) => y[0] - x[0])) out = out.slice(0, o) + rep + out.slice(o + len);
        fs.writeFileSync(file, out);
        filesFixed++;
    }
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
