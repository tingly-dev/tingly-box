const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '../../frontend');
let ts;
try {
    ts = require(require.resolve('typescript', {paths: [root]}));
} catch {
    console.error('TypeScript unavailable. Install the frontend dependencies first.');
    process.exit(2);
}
const languages = ['en', 'zh', 'ru'];
const projects = 'packages/projects/src/';
const plural = /_(one|two|few|many|other|zero)$/;
const literal = n => n && ts.isStringLiteralLike(n) ? n.text : undefined;
const at = n => `frontend/${n.getSourceFile().fileName}:${n.getSourceFile().getLineAndCharacterOfPosition(n.getStart()).line + 1}`;
function parse(file, text) {
    const tree = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if (tree.parseDiagnostics.length) throw Error(`${file}: ${tree.parseDiagnostics[0].messageText}`);
    return tree;
}

// Follow the actual bundle spreads and transcript re-export. Never execute source files.
function resources(files, lang, ns, entry, used) {
    const rows = new Map();
    function visit(file) {
        if (!(file in files)) throw Error(`Missing resource ${file}`);
        const tree = parse(file, files[file]);
        const imports = new Map();
        function walk(node, key) {
            if (ts.isAsExpression(node) || ts.isSatisfiesExpression(node)) return walk(node.expression, key);
            if (ts.isObjectLiteralExpression(node)) {
                for (const prop of node.properties) {
                    if (ts.isSpreadAssignment(prop) && key === ns + ':') {
                        visit(imports.get(prop.expression.getText()));
                    } else if (ts.isPropertyAssignment(prop) && !ts.isComputedPropertyName(prop.name)) {
                        walk(prop.initializer, key + (key.endsWith(':') ? '' : '.') + prop.name.text);
                    } else throw Error(`Unsupported resource ${at(prop)}`);
                }
                return;
            }
            if (literal(node) === undefined || rows.has(key)) throw Error(`Unsupported or duplicate ${key} at ${at(node)}`);
            for (const match of node.text.matchAll(/\$t\(\s*([\w.:-]+)/g)) {
                const nested = match[1].replace(plural, '');
                used.add(nested.includes(':') ? nested : ns + ':' + nested);
            }
            rows.set(key, {lang, key, at: at(node), module: ns + '/' + path.basename(file, '.ts').replace(/^(en|zh|ru)$/, 'transcript')});
        }
        for (const s of tree.statements) {
            if (ts.isImportDeclaration(s) && !s.importClause?.isTypeOnly) {
                const clause = s.importClause;
                const name = clause.name ?? clause.namedBindings.elements[0].name;
                imports.set(name.text, path.posix.join(path.posix.dirname(file), s.moduleSpecifier.text + '.ts'));
            } else if (ts.isExportDeclaration(s)) {
                visit(s.moduleSpecifier.text.replace('@tingly/projects/', projects) + '.ts');
            } else if (ts.isExportAssignment(s)) walk(s.expression, ns + ':');
            else if (ts.isVariableStatement(s) && s.modifiers?.some(m => m.kind === ts.SyntaxKind.ExportKeyword)) {
                walk(s.declarationList.declarations[0].initializer, ns + ':');
            }
        }
    }
    visit(entry);
    if (!rows.size) throw Error(`Empty bundle: ${entry}`);
    return rows;
}

function scan(tree, refs, strings, dynamic, indirect) {
    const project = tree.fileName.startsWith(projects) && !tree.fileName.startsWith(projects + 'transcript/');
    const defaultNS = project ? 'projects' : 'translation';
    const translators = new Map([['t', defaultNS], ['i18n.t', defaultNS]]);
    function walk(n) {
        if (ts.isVariableDeclaration(n) && ts.isObjectBindingPattern(n.name) && n.initializer &&
            ts.isCallExpression(n.initializer) && n.initializer.expression.getText() === 'useTranslation') {
            const ns = n.initializer.arguments[0];
            for (const b of n.name.elements) if ((b.propertyName ?? b.name).getText() === 't') {
                translators.set(b.name.getText(), ns ? literal(ns) : defaultNS);
            }
        }
        if (ts.isStringLiteralLike(n)) strings.add(n.text);
        if (ts.isPropertyAssignment(n) && /Key$/.test(n.name.text) &&
            /^[\w-]+(?:\.[\w-]+)+$/.test(literal(n.initializer) ?? '')) {
            indirect.push({key: defaultNS + ':' + n.initializer.text, at: at(n)});
        }
        if (ts.isJsxAttribute(n) && n.name.getText() === 'i18nKey') {
            const arg = ts.isJsxExpression(n.initializer ?? n) ? n.initializer.expression : n.initializer;
            const key = literal(arg);
            const ns = n.parent.properties.find(p => p.name?.text === 'ns');
            const namespace = ns ? literal(ns.initializer) : defaultNS;
            if (key && namespace) {
                refs.push({keys:[key.includes(':') ? key : namespace + ':' + key], at:at(n), project, count:true});
            } else dynamic.push({at:at(n), key:n.getText()});
        }
        if (!ts.isCallExpression(n)) return ts.forEachChild(n, walk);
        const fixed = ts.isCallExpression(n.expression) && n.expression.expression.getText() === 'i18n.getFixedT';
        if (fixed || translators.has(n.expression.getText())) {
            const [arg, opts] = n.arguments;
            const props = opts && ts.isObjectLiteralExpression(opts) ? opts.properties : [];
            const option = name => props.find(p => p.name?.text === name);
            const bound = fixed ? (n.expression.arguments[1] ? literal(n.expression.arguments[1]) : defaultNS)
                : translators.get(n.expression.getText());
            const ns = option('ns') ? literal(option('ns').initializer) : bound;
            const context = option('context');
            const value = literal(context?.initializer);
            const report = pattern => dynamic.push({at: at(n), key: n.getText().split('\n')[0].slice(0,150), pattern});
            function add(a) {
                if (!a || !ns) return report();
                if (ts.isConditionalExpression(a)) { add(a.whenTrue); add(a.whenFalse); return; }
                if (ts.isAsExpression(a) || ts.isParenthesizedExpression(a)) return add(a.expression);
                const qualify = k => k.includes(':') ? k : ns + ':' + k;
                if (ts.isTemplateExpression(a)) return report([qualify(a.head.text), ...a.templateSpans.map(s => s.literal.text)]);
                const array = ts.isArrayLiteralExpression(a);
                const keys = array ? a.elements.map(literal) : [literal(a)];
                if (!keys.length || keys.some(k => !k)) return report();
                if (context && !value) report([qualify(keys[0]) + '_', '']);
                const candidates = keys.flatMap(k => value ? [qualify(k + '_' + value), qualify(k)] : [qualify(k)]);
                refs.push({keys:candidates, at:at(n), project, uncertain:!!context && !value, count:!!option('count') || props.some(ts.isSpreadAssignment) || (!!opts && !ts.isObjectLiteralExpression(opts))});
            }
            add(arg);
        }
        ts.forEachChild(n, walk);
    }
    walk(tree);
}

function audit(files) {
    const result = {summary:{}, missing:[], gaps:[], plurals:[], fallback:[], unused:[], indirect:[], dynamic:[]};
    const families = new Map(), used = new Set();
    for (const ns of ['translation','projects']) for (const lang of languages) {
        const file = ns === 'translation' ? `src/i18n/locales/${lang}/index.ts` : `${projects}i18n/${lang}.ts`;
        for (const [key, row] of resources(files, lang, ns, file, used)) {
            const id = key.replace(plural, '');
            if (!families.has(id)) families.set(id, []);
            families.get(id).push(row);
            const stats = result.summary[row.module] ??= {en:0,zh:0,ru:0,families:0,unused:0};
            stats[lang]++;
        }
    }
    const refs = [], indirect = [], strings = new Set();
    for (const [file,text] of Object.entries(files)) {
        if (/\/(i18n\/locales|transcript\/locales|mocks|__tests__)\/|\.(test|spec|stories|d)\.tsx?$/.test(file)) continue;
        scan(parse(file,text), refs, strings, result.dynamic, indirect);
    }
    // A dotted *Key property is evidence, not proof that a translator consumes it.
    for (const row of indirect) {
        if (!families.has(row.key.replace(plural, ''))) result.indirect.push(row);
    }
    for (const ref of refs) {
        const hits = ref.keys.filter(key => families.get(key.replace(plural,''))?.some(r => r.key === key || (ref.count && !plural.test(key))));
        for (const key of hits) used.add(key.replace(plural,''));
        if (hits.length || ref.uncertain) continue;
        const key = ref.keys.join(' | ');
        const fallback = ref.project && ref.keys.find(k => k.startsWith('projects:') && families.get(k.replace(/^projects:/,'translation:'))?.some(r => r.module === 'translation/transcript'));
        if (fallback) {
            used.add(fallback.replace(/^projects:/,'translation:'));
            result.fallback.push({key, at:ref.at});
        } else result.missing.push({key, at:ref.at});
    }
    const patterns = result.dynamic.filter(d => d.pattern).map(d => new RegExp('^' +
        d.pattern.map(s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$'));
    const categories = Object.fromEntries(languages.map(l => [l,new Intl.PluralRules(l).resolvedOptions().pluralCategories]));
    for (const [key, rows] of families) {
        const first = rows[0];
        const stats = result.summary[first.module];
        stats.families++;
        for (const lang of languages) {
            const local = rows.filter(r => r.lang === lang);
            if (!local.length) {
                result.gaps.push({...first, lang, key});
                const column = 'gap_' + lang;
                stats[column] = (stats[column] ?? 0) + 1;
            }
            else if (!local.some(r => r.key === key)) {
                for (const suffix of categories[lang]) {
                    const form = key + '_' + suffix;
                    if (!local.some(r => r.key === form)) {
                        result.plurals.push({...local[0], key:form});
                        const column = 'plural_' + lang;
                        stats[column] = (stats[column] ?? 0) + 1;
                    }
                }
            }
        }
        // Config tables and labelKey props can carry keys without a literal t() call.
        if (used.has(key) || strings.has(key) || strings.has(key.split(':')[1]) || patterns.some(p => p.test(key))) continue;
        result.unused.push({key, module:first.module, at:first.at, languages:[...new Set(rows.map(r => r.lang))]});
        stats.unused++;
    }
    return result;
}
module.exports = {audit};

if (require.main === module) {
    try {
        const files = {};
        const roots = ['src', ...fs.readdirSync(path.join(root,'packages')).map(p => `packages/${p}/src`)];
        for (const dir of roots) {
            const base = path.join(root,dir);
            for (const file of fs.readdirSync(base,{recursive:true}).sort()) {
                if (/\.tsx?$/.test(file)) files[path.posix.join(dir,file.replaceAll('\\','/'))] = fs.readFileSync(path.join(base,file),'utf8');
            }
        }
        const result = audit(files);
        if (process.argv.includes('--history')) {
            const {history, retirements} = require('./history.cjs');
            result.removedCalls = retirements(files, result.unused, history());
        }
        if (process.argv.includes('--json')) console.log(JSON.stringify(result,null,2));
        else {
            console.table(result.summary);
            for (const [name,rows] of Object.entries(result)) if (name !== 'summary') {
                console.log(`${name}: ${rows.length}`);
                if (!process.argv.includes('--summary')) for (const row of rows) console.log(row.lang ?? row.languages?.join('/') ?? '*', row.key, row.at, row.commit ?? '', row.removedFrom ?? '');
            }
        }
        if (result.missing.length || result.gaps.length || result.plurals.length) process.exitCode = 1;
    } catch (err) { console.error(err); process.exitCode = 2; }
}
