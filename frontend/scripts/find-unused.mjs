#!/usr/bin/env node
// Find dead code in frontend/: files nothing imports and exports nothing uses.
//
//   node scripts/find-unused.mjs [--files] [--exports]   (default: both)
//
// Uses the TypeScript checker over tsconfig.json's program, so `@/` and `@tingly/*` resolve as
// in the build. Entry roots: src/main.tsx, each package's entry and `exports` map, *.d.ts and
// test files (a file only tests import is reported separately). An export counts as used when
// some import resolves to it, through any re-export chain; `import * as ns`, dynamic import()
// and `vi.mock` of a module count as using every export. It is a report, not a fix: read each
// hit before deleting. Not seen: string-built paths, import.meta.glob, HTML entries, workers
// (`new URL('./x.worker.ts', import.meta.url)`) and files only vite.config.ts imports.
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const ts = require('typescript');
const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const args = new Set(process.argv.slice(2));
const want = (k) => args.size === 0 || args.has(k);

const cfgPath = path.join(root, 'tsconfig.json');
const cfg = ts.getParsedCommandLineOfConfigFile(cfgPath, {}, { ...ts.sys, onUnRecoverableConfigFileDiagnostic: () => {} });
const program = ts.createProgram({ rootNames: cfg.fileNames, options: cfg.options });
const checker = program.getTypeChecker();
const norm = (p) => path.resolve(p);
const ours = program.getSourceFiles().filter((sf) => {
    const f = norm(sf.fileName);
    return f.startsWith(root + path.sep) && !f.includes(`${path.sep}node_modules${path.sep}`);
});
const isTest = (f) => /\.(test|spec)\.tsx?$/.test(f) || f.includes(`${path.sep}test${path.sep}`);
const rel = (f) => path.relative(root, f);

// module file -> files it imports (static, dynamic, re-export, vi.mock)
const edges = new Map();
const wholeModule = new Set(); // modules used as a whole (ns import, dynamic import, vi.mock, export *)
const usedSymbols = new Set();
const resolveModule = (spec, from) => {
    const r = ts.resolveModuleName(spec, from, cfg.options, ts.sys).resolvedModule;
    return r && !r.isExternalLibraryImport ? norm(r.resolvedFileName) : null;
};
const mark = (sym) => {
    if (!sym) return;
    let s = sym;
    const seen = new Set();
    while (s && s.flags & ts.SymbolFlags.Alias && !seen.has(s)) {
        seen.add(s);
        usedSymbols.add(s);
        try { s = checker.getImmediateAliasedSymbol(s); } catch { break; }
    }
    if (s) usedSymbols.add(s);
};

for (const sf of ours) {
    const from = norm(sf.fileName);
    const out = new Set();
    edges.set(from, out);
    const visit = (node) => {
        if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
            const target = resolveModule(node.moduleSpecifier.text, from);
            if (target) out.add(target);
            if (ts.isImportDeclaration(node) && node.importClause) {
                const ic = node.importClause;
                if (ic.name) mark(checker.getSymbolAtLocation(ic.name));
                if (ic.namedBindings) {
                    if (ts.isNamespaceImport(ic.namedBindings)) { if (target) wholeModule.add(target); }
                    else for (const el of ic.namedBindings.elements) mark(checker.getSymbolAtLocation(el.name));
                }
            }
            if (ts.isExportDeclaration(node)) {
                if (!node.exportClause) { if (target) wholeModule.add(`star:${target}:${from}`); }
                else if (ts.isNamedExports(node.exportClause)) for (const el of node.exportClause.elements) mark(checker.getSymbolAtLocation(el.name));
            }
        } else if (ts.isCallExpression(node) && node.arguments.length && ts.isStringLiteralLike(node.arguments[0])) {
            const callee = node.expression.getText(sf);
            if (node.expression.kind === ts.SyntaxKind.ImportKeyword || /^vi\.(mock|doMock|importActual|importMock)$/.test(callee)) {
                const target = resolveModule(node.arguments[0].text, from);
                if (target) { out.add(target); wholeModule.add(target); }
            }
        } else if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument) && ts.isStringLiteral(node.argument.literal)) {
            const target = resolveModule(node.argument.literal.text, from);
            if (target) { out.add(target); wholeModule.add(target); }
        }
        ts.forEachChild(node, visit);
    };
    visit(sf);
}

// `export * from X` in a module that is itself used: propagate to X when the barrel is used whole;
// otherwise named imports through the barrel already resolved via aliases above.
for (const k of [...wholeModule]) {
    if (!k.startsWith('star:')) continue;
    const [, target, barrel] = k.split(':');
    wholeModule.delete(k);
    if (wholeModule.has(barrel)) wholeModule.add(target);
}

// roots
const roots = new Set();
const addRoot = (p) => { const f = norm(p); if (edges.has(f)) roots.add(f); };
addRoot(path.join(root, 'src/main.tsx'));
for (const pkg of fs.readdirSync(path.join(root, 'packages'))) {
    const pj = path.join(root, 'packages', pkg, 'package.json');
    if (!fs.existsSync(pj)) continue;
    const j = JSON.parse(fs.readFileSync(pj, 'utf8'));
    const entries = [j.main, j.types, ...Object.values(j.exports || {})].flat().filter((x) => typeof x === 'string');
    for (const e of entries) {
        const abs = path.join(root, 'packages', pkg, e);
        if (e.includes('*')) {
            const dir = path.dirname(abs);
            if (fs.existsSync(dir)) for (const f of fs.readdirSync(dir)) addRoot(path.join(dir, f));
        } else addRoot(abs);
    }
    addRoot(path.join(root, 'packages', pkg, 'src/main.tsx'));
}
for (const f of edges.keys()) if (f.endsWith('.d.ts')) roots.add(f);

const reach = (starts) => {
    const seen = new Set(starts);
    const stack = [...starts];
    while (stack.length) for (const n of edges.get(stack.pop()) || []) if (!seen.has(n)) { seen.add(n); stack.push(n); }
    return seen;
};
const live = reach([...roots]);
const liveWithTests = reach([...roots, ...[...edges.keys()].filter(isTest)]);

if (want('--files')) {
    const dead = [...edges.keys()].filter((f) => !live.has(f) && !isTest(f) && !f.endsWith('.d.ts')).sort();
    const testOnly = dead.filter((f) => liveWithTests.has(f));
    console.log(`## Unreachable files (${dead.length - testOnly.length})`);
    for (const f of dead.filter((f) => !testOnly.includes(f))) console.log(rel(f));
    console.log(`\n## Reached only from tests (${testOnly.length})`);
    for (const f of testOnly) console.log(rel(f));
}

if (want('--exports')) {
    const hits = [];
    for (const sf of ours) {
        const f = norm(sf.fileName);
        if (isTest(f) || f.endsWith('.d.ts') || !live.has(f) || wholeModule.has(f) || roots.has(f)) continue;
        const msym = checker.getSymbolAtLocation(sf);
        if (!msym) continue;
        for (const ex of checker.getExportsOfModule(msym)) {
            if (usedSymbols.has(ex)) continue;
            const target = ex.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(ex) : ex;
            if (usedSymbols.has(target)) continue;
            const decl = (target.declarations || [])[0];
            if (decl && norm(decl.getSourceFile().fileName) !== f) continue; // re-export of something used elsewhere
            const name = ex.escapedName === 'default' ? 'default' : ex.name;
            const local = name === 'default' ? 0 : (sf.text.match(new RegExp(`\\b${name}\\b`, 'g')) || []).length - 1;
            const line = decl ? sf.getLineAndCharacterOfPosition(decl.getStart()).line + 1 : 0;
            hits.push(`${rel(f)}:${line} ${name}${local > 0 ? ' (used in its own file)' : ''}`);
        }
    }
    console.log(`\n## Exports nothing imports (${hits.length})`);
    for (const h of hits.sort()) console.log(h);
}
