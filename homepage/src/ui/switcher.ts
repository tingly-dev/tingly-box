// The two switchers in the nav, one segmented control each: the product
// ("Tingly Box | Tingly Projects | …", replacing the brand name) and the
// language ("EN | 中文", before the GitHub button). Both list the entries of
// src/products.ts. Every option is a plain link to the page of that product in
// that language, so switching product keeps the language and switching
// language keeps the product. A click remembers both (the site root opens
// them next time), slides the thumb across, then follows the link.
// Keyboard: Tab reaches a switcher, ←/→ (and Home/End) move between its
// options, Enter opens one.
import { CHOICE_KEY, LANGS, LANG_KEY, PRODUCTS, langOf, neighbour, pagePath, siteRoot, type Lang, type Product } from '../products';
import { tr } from './i18n';

const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;

function remember(product: Product, lang: Lang): void {
  try {
    localStorage.setItem(CHOICE_KEY, product.id);
    localStorage.setItem(LANG_KEY, lang.id);
  } catch {
    // Storage off: the pick lasts for this page only.
  }
}

/** Puts the thumb under `link`. */
function place(thumb: HTMLElement, link: HTMLElement): void {
  thumb.style.setProperty('--x', `${link.offsetLeft}px`);
  thumb.style.setProperty('--w', `${link.offsetWidth}px`);
}

interface Option {
  id: string;
  href: string;
  label: string;
  /** Shown instead of `label` on narrow screens. */
  short?: string;
  /** Accessible name when the label is an abbreviation. */
  name?: string;
  title: string;
  hreflang?: string;
  /** What the pick means: the product and language of the page it opens. */
  target: [Product, Lang];
}

function segmented(host: Element, cls: string, label: string, options: Option[], current: string): void {
  const nav = document.createElement('nav');
  nav.className = `switch ${cls}`;
  nav.setAttribute('aria-label', label);
  const thumb = document.createElement('span');
  thumb.className = 'switch-thumb';
  thumb.setAttribute('aria-hidden', 'true');
  nav.append(thumb);

  const links = options.map((o) => {
    const a = document.createElement('a');
    a.href = o.href;
    a.dataset.id = o.id;
    a.title = o.title;
    if (o.hreflang) {
      a.hreflang = o.hreflang;
      a.lang = o.hreflang;
    }
    if (o.name) a.setAttribute('aria-label', o.name);
    const long = document.createElement('span');
    long.className = o.short ? 'switch-long' : '';
    long.textContent = o.label;
    a.append(long);
    if (o.short) {
      const short = document.createElement('span');
      short.className = 'switch-short';
      short.setAttribute('aria-hidden', 'true');
      short.textContent = o.short;
      a.append(short);
    }
    if (o.id === current) a.setAttribute('aria-current', 'page');
    a.addEventListener('click', (e) => {
      remember(...o.target);
      if (o.id === current) {
        e.preventDefault();
        window.scrollTo({ top: 0, behavior: reducedMotion() ? 'auto' : 'smooth' });
        return;
      }
      // A new tab or window: just the link.
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      if (reducedMotion()) return;
      e.preventDefault();
      nav.dataset.moving = '';
      a.classList.add('is-target');
      place(thumb, a);
      window.setTimeout(() => location.assign(a.href), 220);
    });
    a.addEventListener('keydown', (e) => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      const to = step ? neighbour(options, o.id, step) : e.key === 'Home' ? options[0] : e.key === 'End' ? options[options.length - 1] : null;
      if (!to) return;
      e.preventDefault();
      links.find((l) => l.dataset.id === to.id)?.focus();
    });
    return a;
  });
  nav.append(...links);
  host.replaceWith(nav);

  const own = links.find((l) => l.dataset.id === current)!;
  const settle = () => place(thumb, own);
  settle();
  // Web fonts change the labels' widths once they load.
  void document.fonts?.ready.then(settle);
  window.addEventListener('resize', settle);
  // Back from the next page (bfcache): the thumb returns home.
  window.addEventListener('pageshow', () => {
    delete nav.dataset.moving;
    for (const l of links) l.classList.remove('is-target');
    settle();
  });
}

export function mountSwitchers(products: readonly Product[] = PRODUCTS, langs: readonly Lang[] = LANGS): void {
  const product = products.find((p) => p.id === document.body.dataset.product) ?? products[0];
  const lang = langOf(document.documentElement.lang, langs);
  const root = siteRoot(location.pathname, product, lang);

  const productHost = document.querySelector('[data-product-switch]');
  if (productHost && products.length > 1) {
    segmented(productHost, 'switch-product', tr({ en: 'Products', zh: '产品' }), products.map((p) => ({
      id: p.id,
      href: root + pagePath(p, lang),
      label: p.name,
      short: p.name.replace(/^Tingly /, ''),
      title: p.tagline[lang.id] ?? p.tagline.en,
      target: [p, lang],
    })), product.id);
  }
  const langHost = document.querySelector('[data-lang-switch]');
  if (langHost && langs.length > 1) {
    segmented(langHost, 'switch-lang', tr({ en: 'Language', zh: '语言' }), langs.map((l) => ({
      id: l.id,
      href: root + pagePath(product, l),
      label: l.label,
      name: l.name,
      title: l.name,
      hreflang: l.htmlLang,
      target: [product, l],
    })), lang.id);
  }
}
