#!/usr/bin/env node
// Domain boundaries in frontend/src (`.design/frontend-refactor.md` §5).
//
// Every folder under src/features/ is a domain. Its index.ts is a list, not a barrel: it
// exports `publicModules`, the domain's files (paths relative to the domain, no extension) that
// other domains and shared code may import, directly by path. Checked here:
//   - every domain has an index.ts with a `publicModules` list naming existing files;
//   - code outside a domain imports only its listed modules (static or dynamic import). The
//     route table (src/routes/) may also lazy-import a page. Tests and src/mocks/ fixtures are
//     exempt (they reach into internals on purpose);
//   - nothing imports an index.ts (import the module itself);
//   - shared layers (SHARED_NO_DOMAIN) import no domain at all, apart from DOMAIN_IMPORT_ALLOWED;
//   - shared layers (SHARED) never import a page (a file the route table lazy-imports).
//
//   node scripts/check-feature-boundaries.mjs
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const src = path.join(root, 'src');
const features = path.join(src, 'features');
const SHARED = ['components', 'hooks', 'utils', 'services', 'contexts', 'constants', 'types', 'styles', 'layout', 'shell', 'host', 'theme', 'i18n'];
const SHARED_NO_DOMAIN = ['components', 'hooks', 'utils', 'services', 'contexts', 'constants', 'types', 'styles', 'theme'];
const DOMAIN_IMPORT_ALLOWED = new Set([
    'src/contexts/AuthContext.tsx', // ends the design session on logout
    'src/contexts/FeatureFlagsContext.tsx', // powerUps flag registry
    'src/services/serviceProviders.ts', // provider cloud credential schema
]);

const walk = (dir, out = []) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
        const p = path.join(dir, e.name);
        if (e.isDirectory()) walk(p, out);
        else if (/\.(tsx?|mts)$/.test(e.name) && !e.name.endsWith('.d.ts')) out.push(p);
    }
    return out;
};
const isFile = (p) => fs.existsSync(p) && fs.statSync(p).isFile();
const EXT = ['', '.ts', '.tsx', '/index.ts', '/index.tsx'];
const resolveSpec = (importer, spec) => {
    let base;
    if (spec.startsWith('@/')) base = path.join(src, spec.slice(2));
    else if (spec.startsWith('.')) base = path.resolve(path.dirname(importer), spec);
    else return null;
    base = base.replace(/[?#].*$/, '');
    for (const e of EXT) if (isFile(base + e)) return base + e;
    return null;
};
const domainOf = (file) => {
    const rel = path.relative(features, file);
    return rel.startsWith('..') ? null : rel.split(path.sep)[0];
};
const topFolder = (file) => path.relative(src, file).split(path.sep)[0];
const rel = (f) => path.relative(root, f);

const errors = [];
const publicOf = new Map(); // domain -> Set(abs file)
const entries = new Set();
for (const d of fs.readdirSync(features, { withFileTypes: true })) {
    if (!d.isDirectory()) continue;
    const entry = path.join(features, d.name, 'index.ts');
    if (!isFile(entry)) { errors.push(`src/features/${d.name}: no index.ts (the list of public modules)`); continue; }
    entries.add(entry);
    const text = fs.readFileSync(entry, 'utf8');
    const m = text.match(/export const publicModules = \[([\s\S]*?)\] as const;/);
    if (!m) { errors.push(`${rel(entry)}: no \`export const publicModules = [...] as const\` list`); continue; }
    if (/^\s*(import|export\s+(\*|\{|type\b|default\b))/m.test(text.replace(m[0], ''))) {
        errors.push(`${rel(entry)}: index.ts is a list, not a barrel; keep only publicModules`);
    }
    const set = new Set();
    for (const s of m[1].matchAll(/['"]([^'"]+)['"]/g)) {
        const f = resolveSpec(entry, `./${s[1]}`);
        if (!f || f === entry) errors.push(`${rel(entry)}: listed module '${s[1]}' does not exist`);
        else set.add(f);
    }
    publicOf.set(d.name, set);
}

// a page is a file the route table lazy-imports
const pages = new Set();
for (const f of walk(path.join(src, 'routes'))) {
    for (const m of fs.readFileSync(f, 'utf8').matchAll(/\bimport\s*\(\s*(['"])([^'"\n]+)\1/g)) {
        const t = resolveSpec(f, m[2]);
        if (t) pages.add(t);
    }
}

const RE = /(\bfrom\s*|\bimport\s*\(\s*|\bimport\s+)(['"])([^'"\n]+)\2/g;
for (const file of walk(src)) {
    const exempt = /\.test\.tsx?$/.test(file) || file.includes(`${path.sep}test${path.sep}`) || file.startsWith(path.join(src, 'mocks') + path.sep);
    const text = fs.readFileSync(file, 'utf8');
    const own = domainOf(file);
    const where = rel(file);
    for (const m of text.matchAll(RE)) {
        const target = resolveSpec(file, m[3]);
        if (!target) continue;
        const td = domainOf(target);
        if (entries.has(target)) {
            errors.push(`${where}: imports ${m[3]}, a domain's index.ts; import the listed module itself`);
            continue;
        }
        if (exempt) continue;
        if (td && SHARED_NO_DOMAIN.includes(topFolder(file)) && !DOMAIN_IMPORT_ALLOWED.has(where)) {
            errors.push(`${where}: a shared layer imports features/${td}; move this file into the domain, or the imported code out of it`);
        }
        if (SHARED.includes(topFolder(file)) && pages.has(target)) {
            errors.push(`${where}: shared code imports the page ${rel(target)}`);
        }
        if (!td || td === own) continue;
        if (topFolder(file) === 'routes' && pages.has(target)) continue;
        if (publicOf.get(td)?.has(target)) continue;
        errors.push(`${where}: imports ${m[3]}, which features/${td}/index.ts does not list as public; list it there or use a listed module`);
    }
}

if (errors.length) {
    console.error(errors.join('\n'));
    console.error(`feature boundaries: ${errors.length} violation(s) (.design/frontend-refactor.md §5)`);
    process.exit(1);
}
console.log(`feature boundaries: ok (${publicOf.size} domains)`);
