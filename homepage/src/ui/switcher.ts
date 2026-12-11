// The product switcher in the nav: one segmented control, "Tingly Box |
// Tingly Projects | …", listing every product in src/products.ts. Each option
// is a link to that product's page, so it works without JS-only routing and
// every page has its own URL. A click remembers the pick (the root page then
// opens it next time), slides the thumb across, then follows the link.
// Keyboard: Tab reaches the switcher, ←/→ (and Home/End) move between the
// options, Enter opens one.
import { CHOICE_KEY, PRODUCTS, neighbour, productPath, siteRoot, type Product } from '../products';

const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;

function remember(id: string): void {
  try {
    localStorage.setItem(CHOICE_KEY, id);
  } catch {
    // Storage off: the pick lasts for this page only.
  }
}

/** Puts the thumb under `link`. */
function place(thumb: HTMLElement, link: HTMLElement): void {
  thumb.style.setProperty('--x', `${link.offsetLeft}px`);
  thumb.style.setProperty('--w', `${link.offsetWidth}px`);
}

export function mountSwitcher(products: readonly Product[] = PRODUCTS): void {
  const host = document.querySelector<HTMLElement>('[data-product-switch]');
  if (!host || products.length < 2) return;
  const current = products.find((p) => p.id === document.body.dataset.product) ?? products[0];
  const root = siteRoot(location.pathname, current);

  const nav = document.createElement('nav');
  nav.className = 'switch';
  nav.setAttribute('aria-label', 'Products');
  const thumb = document.createElement('span');
  thumb.className = 'switch-thumb';
  thumb.setAttribute('aria-hidden', 'true');
  nav.append(thumb);

  const links = products.map((p) => {
    const a = document.createElement('a');
    a.href = root + productPath(p);
    a.dataset.id = p.id;
    a.title = p.tagline;
    // The short name ("Box") stands in on narrow screens; the full one is the accessible name.
    a.innerHTML = `<span class="switch-long"></span><span class="switch-short" aria-hidden="true"></span>`;
    a.querySelector('.switch-long')!.textContent = p.name;
    a.querySelector('.switch-short')!.textContent = p.name.replace(/^Tingly /, '');
    if (p.id === current.id) a.setAttribute('aria-current', 'page');
    a.addEventListener('click', (e) => {
      remember(p.id);
      if (p.id === current.id) {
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
      const to = step ? neighbour(p.id, step, products) : e.key === 'Home' ? products[0] : e.key === 'End' ? products[products.length - 1] : null;
      if (!to) return;
      e.preventDefault();
      links.find((l) => l.dataset.id === to.id)?.focus();
    });
    return a;
  });
  nav.append(...links);
  host.replaceWith(nav);

  const own = links.find((l) => l.dataset.id === current.id)!;
  const settle = () => place(thumb, own);
  settle();
  // Web fonts change the labels' widths once they load.
  void document.fonts?.ready.then(settle);
  window.addEventListener('resize', settle);
  // Back from the next product's page (bfcache): the thumb returns home.
  window.addEventListener('pageshow', () => {
    delete nav.dataset.moving;
    for (const l of links) l.classList.remove('is-target');
    settle();
  });
}
