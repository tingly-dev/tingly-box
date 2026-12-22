// node --test (type stripping): `pnpm test`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';
import { PLACES, VIEW, along, route } from './hero/layout.ts';
import { BEATS, BOTS, REST_MS, STEP_MS, THREADS, at, edges, lives, roundMs, timeline } from './hero/beats.ts';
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
  assert.deepEqual(LANGS.flatMap((l) => PRODUCTS.map((p) => pagePath(p, l))), ['', 'projects/', 'design/', 'zh/', 'zh/projects/', 'zh/design/']);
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
  assert.equal(neighbour(PRODUCTS, PRODUCTS.at(-1)!.id, 1).id, 'box');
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

test('the Projects hero: every beat has steps, every step a message', () => {
  assert.ok(BEATS.length >= 5);
  for (const beat of BEATS) {
    assert.ok(beat.length > 0);
    for (const step of beat) for (const [a, b] of step) assert.notEqual(a, b);
  }
});

test('the Projects hero: the clock maps to steps, beats and packet progress', () => {
  const steps = timeline();
  assert.equal(roundMs(), steps.length * STEP_MS + REST_MS);
  assert.deepEqual(at(0), { index: 0, beat: 0, progress: 0 });
  assert.equal(at(STEP_MS).index, 1);
  assert.equal(at(STEP_MS).beat, steps[1].beat);
  assert.equal(at(STEP_MS * 2 - 1).progress, 1);
  // resting at the end of a round, then round two starts over
  assert.equal(at(steps.length * STEP_MS + 10).index, -1);
  assert.equal(at(roundMs() + 5).index, 0);
});

test('the Projects hero: you reach the coordinator only through the bots; every thread that works lands on GitHub', () => {
  const keys = edges().map(([a, b]) => [a, b].sort().join('|'));
  assert.equal(new Set(keys).size, keys.length);
  assert.ok(!keys.includes('coord|you'));
  for (const bot of BOTS) {
    assert.ok(keys.includes(`${bot}|you`), bot);
    assert.ok(keys.includes(`${bot}|coord`.split('|').sort().join('|')), bot);
  }
  const started = THREADS.filter((t) => lives(timeline().length - 1)[t] !== 'absent');
  assert.ok(started.length >= 7, 'the matrix fills up');
  for (const t of started) assert.ok(keys.includes(`gh|${t}`), t);
});

test('the Projects hero: threads come and go in the matrix', () => {
  const steps = timeline();
  const count = (i: number, life: string) => Object.values(lives(i)).filter((l) => l === life).length;
  assert.equal(count(-1, 'running'), 0);
  // the number at work rises, then falls as work lands
  const running = steps.map((_, i) => count(i, 'running'));
  const peak = Math.max(...running);
  assert.ok(peak >= 5, `peak ${peak}`);
  assert.ok(running.indexOf(peak) > 1 && running.indexOf(peak) < steps.length - 1);
  // some leave while others start
  assert.ok(steps.some((_, i) => count(i, 'gone') > 0 && count(i + 1, 'running') > count(i, 'running')));
  // the round ends with every thread gone
  assert.equal(count(steps.length, 'running') + count(steps.length, 'done'), 0);
});

test('the Projects hero: a thread only talks while it is there', () => {
  const steps = timeline();
  steps.forEach(({ step }, i) => {
    const before = lives(i - 1);
    for (const [a] of step) if (a in before) assert.ok(before[a as keyof typeof before] === 'running', `step ${i}: ${a} sends while ${before[a as keyof typeof before]}`);
  });
});

test('the Projects hero: top to bottom, you · bots · Tingly Box · threads · resources', () => {
  const y = (id: string) => PLACES[id as keyof typeof PLACES].y;
  const maxY = (ids: readonly string[]) => Math.max(...ids.map(y));
  const minY = (ids: readonly string[]) => Math.min(...ids.map(y));
  assert.ok(y('you') < minY(BOTS));
  assert.ok(maxY(BOTS) < y('coord'));
  assert.ok(y('coord') < minY(THREADS));
  assert.ok(maxY(THREADS) < minY(['gh', 'know', 'sandbox', 'fs']));
  for (const p of Object.values(PLACES)) {
    assert.ok(p.x - p.size / 2 >= VIEW.x && p.x + p.size / 2 <= VIEW.x + VIEW.w);
    assert.ok(p.y - p.size / 2 >= VIEW.y && p.y + p.size / 2 <= VIEW.y + VIEW.h);
  }
});

test('the Projects hero: no edge runs across a tile it does not connect', () => {
  // the story's edges, and every thread → resource flash the threads send at random
  const flashes = THREADS.flatMap((t) => (['gh', 'know', 'sandbox', 'fs'] as const).map((r) => [t, r] as [typeof t, typeof r]));
  for (const [a, b] of [...edges(), ...flashes]) {
    const pts = route(a, b);
    for (let i = 0; i <= 400; i++) {
      const [x, y] = along(pts, i / 400);
      for (const [id, p] of Object.entries(PLACES)) {
        if (id === a || id === b) continue;
        const half = p.size / 2 + 4;
        assert.ok(Math.abs(x - p.x) > half || Math.abs(y - p.y) > half, `${a}→${b} crosses ${id} at ${x.toFixed(0)},${y.toFixed(0)}`);
      }
    }
  }
});

test('the Projects hero: every line runs straight down or across, top half included', () => {
  for (const [a, b] of edges()) {
    const pts = route(a, b);
    for (let i = 1; i < pts.length; i++) {
      assert.ok(pts[i][0] === pts[i - 1][0] || pts[i][1] === pts[i - 1][1], `${a}→${b} segment ${i} is diagonal`);
    }
  }
});

test('the Projects hero: a route back is the route there, reversed', () => {
  assert.deepEqual(route('s5', 'coord'), [...route('coord', 's5')].reverse());
  assert.deepEqual(along([[0, 0], [10, 0], [10, 10]], 0.75), [10, 5]);
});
