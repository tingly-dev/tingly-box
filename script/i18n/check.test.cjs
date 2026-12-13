const {test} = require('node:test');
const assert = require('node:assert/strict');
const {audit} = require('./check.cjs');

function run(code, en, zh = en, ru = en) {
    const files = {'packages/ui/src/Test.tsx': code};
    for (const [lang, body] of Object.entries({en, zh, ru})) {
        files[`src/i18n/locales/${lang}/index.ts`] = `import app from './app'; export default {...app}`;
        files[`src/i18n/locales/${lang}/app.ts`] = `export default {menu:{${body}}}`;
        files[`packages/projects/src/i18n/${lang}.ts`] = `export const ${lang} = {menu:{project:'ok'}}`;
    }
    return audit(files);
}

test('missing calls, language holes, locations and unused candidates', () => {
    const r = run(`// t('ignored')\nt('menu.bad'); t('menu.good')`, `good:'ok', old:'old'`, `old:'旧'`);
    assert.deepEqual(r.missing.map(x => x.key), ['translation:menu.bad']);
    assert.match(r.missing[0].at, /Test.tsx:2$/);
    assert.deepEqual(r.gaps.map(x => [x.lang,x.key]), [['zh','translation:menu.good']]);
    assert.deepEqual(r.unused.map(x => x.key), ['translation:menu.old','projects:menu.project']);
});

test('namespace, context, fallback array, dynamic prefix and opaque call', () => {
    const r = run(`const {t: tr}=useTranslation('projects'); tr('menu.project');
        t('menu.name',{context:'male'}); t(['menu.optional','menu.good']);
        t(\`menu.tab.\${id}\`); t(variable);`, `name_male:'A', good:'ok', tab:{x:'X'}`);
    assert.equal(r.missing.length + r.unused.length, 0);
    assert.equal(r.dynamic.length, 2);
});

test('plural categories are locale-specific, base form can cover all counts', () => {
    const r = run(`t('menu.n',{count})`, `n_one:'1', n_other:'n'`, `n:'n'`, `n_one:'1', n_other:'n'`);
    assert.deepEqual(r.plurals.map(x => x.key).sort(), ['translation:menu.n_few','translation:menu.n_many']);
    assert.equal(r.gaps.length + r.missing.length, 0);
});

test('Trans, fixed translator, explicit namespace, and non-transcript fallback boundary', () => {
    const r = run(`<Trans i18nKey="menu.absent"/>; i18n.getFixedT(lang)('menu.fixed');
        t('projects:menu.project'); t('menu.good', {ns:'projects'})`, `good:'ok', fixed:'F'`);
    assert.deepEqual(r.missing.map(x => x.key), ['translation:menu.absent','projects:menu.good']);
});

test('standalone fallback is reported separately from embedded namespace hits', () => {
    const files = {'packages/projects/src/Test.tsx': `t('projects.transcript.title'); t('projects.transcript.missing')`};
    for (const lang of ['en','zh','ru']) {
        files[`src/i18n/locales/${lang}/index.ts`] = `export {default} from '@tingly/projects/transcript/locales/${lang}'`;
        files[`packages/projects/src/transcript/locales/${lang}.ts`] = `export default {projects:{transcript:{title:'T'}}}`;
        files[`packages/projects/src/i18n/${lang}.ts`] = `export const ${lang} = {rail:{name:'ok'}}`;
    }
    const r = audit(files);
    assert.deepEqual(r.fallback.map(x => x.key), ['projects:projects.transcript.title']);
    assert.deepEqual(r.missing.map(x => x.key), ['projects:projects.transcript.missing']);
});

test('indirect missing label is advisory and inline default does not supply a resource', () => {
    const r = run(`const item={labelKey:'menu.none'}; t(item.labelKey); t('menu.absent',{defaultValue:'OK'})`, `good:'ok'`);
    assert.deepEqual(r.indirect.map(x => x.key), ['translation:menu.none']);
    assert.deepEqual(r.missing.map(x => x.key), ['translation:menu.absent']);
});

test('retirement requires deleted production usage and no remaining segment evidence', () => {
    const {retirements} = require('./history.cjs');
    const files = {'src/App.tsx': `const suffix = 'keptTab'; t('menu.' + suffix)`};
    const patch = `commit abc1234
--- a/frontend/src/App.tsx
- t('menu.oldTab'); t('menu.keptTab');
+ t('menu.newTab');
--- a/frontend/src/App.test.tsx
- t('menu.testOnly');
--- a/frontend/packages/projects/src/View.tsx
- t('menu.wrongNamespace');`;
    const unused = ['oldTab','keptTab','newTab','testOnly','wrongNamespace','neverUsed'].map(k => ({key:'translation:menu.' + k}));
    const rows = retirements(files, unused, patch);
    assert.deepEqual(rows.map(r => r.key), ['translation:menu.oldTab']);
    assert.equal(rows[0].commit, 'abc1234');
});

test('nested translations and dynamic contexts protect the entire family', () => {
    const r = run(`t('menu.card',{context: kind}); t('menu.title')`, `card_wide:'W', card_small:'S', title:'$t(menu.embedded)', embedded:'E'`);
    assert.deepEqual(r.unused.map(x => x.key), ['projects:menu.project']);
});
