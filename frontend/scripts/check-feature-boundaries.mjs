#!/usr/bin/env node
// Domain boundaries in frontend/src (`.design/frontend-refactor.md` §5).
//
// A domain is a folder under src/features/; its index.ts(x) is its public entry. For a checked
// domain, code outside it may import only that entry, never an internal file:
//   - except the route table (src/routes/) lazily importing a `*Page.tsx` route entry;
//   - test files are exempt (they mock internals).
// A domain entry must not re-export a `*Page.tsx` file, so pages stay lazy. Shared layers (the
// folders below SHARED) must not import a `*Page.tsx` file at all.
//
// The shared layers below SHARED_NO_DOMAIN must not import a domain at all (they are what
// domains build on); DOMAIN_IMPORT_ALLOWED lists the known exceptions (.design/frontend-refactor.md §5.3).
//
// Only the domains in CHECKED are enforced: the layout moves come first (plain git mv), and a
// domain joins CHECKED once its outside imports go through its entry.
//
//   node scripts/check-feature-boundaries.mjs
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const src = path.join(root, 'src');
const features = path.join(src, 'features');
const CHECKED = ['logs'];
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

const entryOf = (domain) => ['index.ts', 'index.tsx'].map((n) => path.join(features, domain, n)).find(isFile);
const domains = new Map();
for (const d of fs.readdirSync(features, { withFileTypes: true })) {
    if (!d.isDirectory() || !CHECKED.includes(d.name)) continue;
    const entry = entryOf(d.name);
    if (entry) domains.set(d.name, entry);
}
const domainOf = (file) => {
    const rel = path.relative(features, file);
    if (rel.startsWith('..')) return null;
    return rel.split(path.sep)[0];
};
const isPage = (file) => /Page\.tsx$/.test(file);
const topFolder = (file) => path.relative(src, file).split(path.sep)[0];

const RE = /(?:\bfrom\s*|\bimport\s*\(\s*|\bimport\s+)(['"])([^'"\n]+)\1/g;
const errors = [];
for (const file of walk(src)) {
    if (/\.test\.tsx?$/.test(file) || file.includes(`${path.sep}test${path.sep}`)) continue;
    const text = fs.readFileSync(file, 'utf8');
    const own = domainOf(file);
    const rel = path.relative(root, file);
    for (const m of text.matchAll(RE)) {
        const target = resolveSpec(file, m[2]);
        if (!target) continue;
        const td = domainOf(target);
        if (td && SHARED_NO_DOMAIN.includes(topFolder(file)) && !DOMAIN_IMPORT_ALLOWED.has(rel)) {
            errors.push(`${rel}: a shared layer imports features/${td}; move this file into the domain, or the imported code out of it`);
        }
        if (SHARED.includes(topFolder(file)) && isPage(target)) {
            errors.push(`${rel}: shared code imports the page ${path.relative(root, target)}`);
        }
        if (own && domains.get(own) === file && isPage(target)) {
            errors.push(`${rel}: a domain entry must not re-export a page (${m[2]})`);
        }
        if (!td || td === own || !domains.has(td)) continue;
        if (target === domains.get(td)) continue;
        if (topFolder(file) === 'routes' && isPage(target)) continue;
        errors.push(`${rel}: imports ${m[2]}, an internal file of features/${td}; import '@/features/${td}' instead`);
    }
}

if (errors.length) {
    console.error(errors.join('\n'));
    console.error(`feature boundaries: ${errors.length} violation(s) (.design/frontend-refactor.md §5)`);
    process.exit(1);
}
console.log(`feature boundaries: ok (${domains.size} domain(s) with an entry)`);
