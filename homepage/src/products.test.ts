// node --test (type stripping): `pnpm test`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';
import { stateAt, shownAt } from './hero/projects.ts';
import {
  CHOICE_KEY, DEFAULT_LANG, DEFAULT_PRODUCT, LANGS, LANG_KEY, PRODUCTS,
  browserLang, langOf, neighbour, pagePath, redirectFor, redirectScript, siteRoot, type Lang, type Product,
} from './products.ts';

const box = DEFAULT_PRODUCT;
const projects = PRODUCTS.find((p) => p.id === 'projects')!;
const en = DEFAULT_LANG;
const zh = LANGS.find((l) => l.id === 'zh')!;

test('Tingly Box in English is the root; every page has its own folder', () => {
  assert.equal(box.id, 'box');
  assert.equal(en.id, 'en');
  assert.deepEqual(LANGS.flatMap((l) => PRODUCTS.map((p) => pagePath(p, l))), ['', 'projects/', 'zh/', 'zh/projects/']);
  assert.equal(new Set(PRODUCTS.map((p) => p.id)).size, PRODUCTS.length);
  assert.equal(new Set(LANGS.map((l) => l.id)).size, LANGS.length);
});

test('every product has a tagline in every language', () => {
  for (const p of PRODUCTS) for (const l of LANGS) assert.ok(p.tagline[l.id], `${p.id} ${l.id}`);
});

test('langOf reads <html lang>', () => {
  assert.equal(langOf('zh-CN').id, 'zh');
  assert.equal(langOf('en').id, 'en');
  assert.equal(langOf('').id, 'en');
  assert.equal(langOf('fr').id, 'en');
});

test('siteRoot finds the root under GitHub Pages, a custom domain and index.html', () => {
  assert.equal(siteRoot('/tingly-box/', box, en), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/index.html', box, en), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/projects/', projects, en), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/zh/', box, zh), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/zh/projects/index.html', projects, zh), '/tingly-box/');
  assert.equal(siteRoot('/zh/projects/', projects, zh), '/');
  assert.equal(siteRoot('/', box, en), '/');
});

test('the root opens the last product and language, else the browser language', () => {
  assert.equal(redirectFor({ product: null, lang: null }), null);
  assert.equal(redirectFor({ product: 'box', lang: 'en' }), null);
  assert.equal(redirectFor({ product: 'projects', lang: null }), 'projects/');
  assert.equal(redirectFor({ product: 'projects', lang: 'zh' }), 'zh/projects/');
  assert.equal(redirectFor({ product: 'box', lang: 'zh' }), 'zh/');
  // nothing picked: the first browser language the site has
  assert.equal(redirectFor({ product: null, lang: null }, ['zh-CN', 'en']), 'zh/');
  assert.equal(redirectFor({ product: null, lang: null }, ['en-US', 'zh-CN']), null);
  assert.equal(redirectFor({ product: null, lang: null }, ['fr', 'zh-TW']), 'zh/');
  // a pick beats the browser
  assert.equal(redirectFor({ product: null, lang: 'en' }, ['zh-CN']), null);
  // unknown ids fall back
  assert.equal(redirectFor({ product: 'removed', lang: 'xx' }), null);
});

test('browserLang matches on the primary subtag', () => {
  assert.equal(browserLang(['ZH-hans-CN'])?.id, 'zh');
  assert.equal(browserLang(['de', 'ja']), undefined);
});

test('arrow keys wrap around', () => {
  assert.equal(neighbour(PRODUCTS, 'box', 1).id, 'projects');
  assert.equal(neighbour(PRODUCTS, 'projects', 1).id, 'box');
  assert.equal(neighbour(LANGS, 'en', -1).id, 'zh');
});

test('a third product or language needs only its registry entry', () => {
  const products: Product[] = [...PRODUCTS, { id: 'next', name: 'Tingly Next', tagline: { en: '', zh: '' } }];
  const langs: Lang[] = [...LANGS, { id: 'ja', label: '日本語', name: '日本語', htmlLang: 'ja' }];
  assert.equal(redirectFor({ product: 'next', lang: 'ja' }, [], products, langs), 'ja/next/');
  assert.match(redirectScript(products, langs), /"next":"next\/"/);
  assert.match(redirectScript(products, langs), /"ja":"ja\/"/);
});

// Runs the inlined script against a fake page.
function run(stored: { product?: string | null; lang?: string | null }, opts: { hash?: string; search?: string; languages?: string[] } = {}): string | null {
  let to: string | null = null;
  runInNewContext(redirectScript(), {
    window: {
      localStorage: { getItem: (k: string) => (k === CHOICE_KEY ? stored.product ?? null : k === LANG_KEY ? stored.lang ?? null : null) },
      navigator: { languages: opts.languages ?? [] },
    },
    location: { hash: opts.hash ?? '', search: opts.search ?? '', replace: (u: string) => { to = u; } },
  });
  return to;
}

test('the inlined script gives the same answer as redirectFor', () => {
  const ids = [null, ...PRODUCTS.map((p) => p.id), 'removed'];
  const langIds = [null, ...LANGS.map((l) => l.id), 'xx'];
  const browsers = [[], ['zh-CN'], ['en-US', 'zh-CN'], ['fr']];
  for (const product of ids) for (const lang of langIds) for (const languages of browsers) {
    assert.equal(run({ product, lang }, { languages }), redirectFor({ product, lang }, languages), JSON.stringify({ product, lang, languages }));
  }
});

test('the inlined script keeps the query, and stays for a section link or unreadable storage', () => {
  assert.equal(run({ product: 'projects', lang: 'zh' }, { search: '?utm=x' }), 'zh/projects/?utm=x');
  assert.equal(run({ product: 'projects' }, { hash: '#start' }), null);
  assert.doesNotThrow(() => runInNewContext(redirectScript(), {
    window: { localStorage: { getItem: () => { throw new Error('denied'); } }, navigator: {} },
    location: { hash: '', search: '', replace: () => assert.fail('no redirect') },
  }));
});

test('the Projects hero: states and timed elements per scene', () => {
  const spec = '3:working 4:waiting 5:working 7:ready';
  assert.equal(stateAt(spec, 2), undefined);
  assert.equal(stateAt(spec, 3), 'working');
  assert.equal(stateAt(spec, 4), 'waiting');
  assert.equal(stateAt(spec, 6), 'working');
  assert.equal(stateAt(spec, 7), 'ready');
  assert.equal(shownAt(4, 5, 3), false);
  assert.equal(shownAt(4, 5, 4), true);
  assert.equal(shownAt(4, 5, 5), false);
  assert.equal(shownAt(6, undefined, 7), true);
});
