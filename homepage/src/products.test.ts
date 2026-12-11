// node --test (type stripping): `pnpm test`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';
import { CHOICE_KEY, DEFAULT_PRODUCT, PRODUCTS, neighbour, productPath, redirectFor, redirectScript, siteRoot, type Product } from './products.ts';

const projects = PRODUCTS.find((p) => p.id === 'projects')!;

test('Tingly Box is the default, at the root; every product has a unique id', () => {
  assert.equal(DEFAULT_PRODUCT.id, 'box');
  assert.deepEqual(PRODUCTS.map(productPath), ['', 'projects/']);
  assert.equal(new Set(PRODUCTS.map((p) => p.id)).size, PRODUCTS.length);
});

test('siteRoot finds the root under GitHub Pages, a custom domain and index.html', () => {
  assert.equal(siteRoot('/tingly-box/', DEFAULT_PRODUCT), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/index.html', DEFAULT_PRODUCT), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/projects/', projects), '/tingly-box/');
  assert.equal(siteRoot('/tingly-box/projects/index.html', projects), '/tingly-box/');
  assert.equal(siteRoot('/projects/', projects), '/');
  assert.equal(siteRoot('/', DEFAULT_PRODUCT), '/');
});

test('the root sends a visitor to the product picked last, and only to a known other one', () => {
  assert.equal(redirectFor('projects'), 'projects/');
  assert.equal(redirectFor('box'), null);
  assert.equal(redirectFor(null), null);
  assert.equal(redirectFor('removed'), null);
});

test('arrow keys wrap around the products', () => {
  assert.equal(neighbour('box', 1).id, 'projects');
  assert.equal(neighbour('projects', 1).id, 'box');
  assert.equal(neighbour('box', -1).id, 'projects');
});

test('a third product needs only its registry entry', () => {
  const three: Product[] = [...PRODUCTS, { id: 'next', name: 'Tingly Next', tagline: '' }];
  assert.equal(redirectFor('next', three), 'next/');
  assert.equal(neighbour('projects', 1, three).id, 'next');
  assert.match(redirectScript(three), /"next":"next\/"/);
});

// Runs the inlined script against a fake page.
function run(stored: string | null, hash = '', search = ''): string | null {
  let to: string | null = null;
  runInNewContext(redirectScript(), {
    location: { hash, search, replace: (u: string) => { to = u; } },
    localStorage: { getItem: (k: string) => (k === CHOICE_KEY ? stored : null) },
  });
  return to;
}

test('the inlined redirect script', () => {
  assert.equal(run(null), null);
  assert.equal(run('box'), null);
  assert.equal(run('projects'), 'projects/');
  assert.equal(run('projects', '', '?utm=x'), 'projects/?utm=x');
  // A link to a section of the Tingly Box page stays on it.
  assert.equal(run('projects', '#start'), null);
  assert.equal(run('removed'), null);
});

test('the redirect script survives storage that throws', () => {
  assert.doesNotThrow(() => runInNewContext(redirectScript(), {
    location: { hash: '', search: '', replace: () => assert.fail('no redirect') },
    localStorage: { getItem: () => { throw new Error('denied'); } },
  }));
});
