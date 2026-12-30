// The Tingly Design hero: ask in a sentence, get a design. A request types
// itself at the top, a message travels to one of the six kinds, and that kind's
// moving sample (./samples) pops up large underneath, with its name. A click on
// a kind shows its sample. Reduced motion: a still sample; the click still
// switches it.
import { tr } from '../ui/i18n';
import { iconSvg } from '../ui/icons';
import { along, type Point } from './layout';
import { drawSample, type SampleKind } from './samples';

const NS = 'http://www.w3.org/2000/svg';
const ease = (t: number): number => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);
const TYPE_MS = 900;
const TRAVEL_MS = 500;
/** How long a sample stays before the next request is typed. */
const SAMPLE_MS = 3600;
const CHANGE_MS = TYPE_MS + TRAVEL_MS + SAMPLE_MS;
const ROUNDS = 2;
const TILE_Y = 110;
/** The sample card, under the row of kinds. */
const CARD = { x: 10, y: 182, w: 540, h: 400 };

interface Kind { id: SampleKind; icon: string; name: string; says: string; ask: string }

export function startDesignGraph(svg: SVGSVGElement): void {
  const el = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, parent: Element = svg): SVGElementTagNameMap[K] => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
    parent.append(n);
    return n;
  };
  const icon = (name: string, size: number, parent: Element, x = -size / 2, y = -size / 2): void => {
    const node = new DOMParser().parseFromString(iconSvg(name), 'image/svg+xml').documentElement;
    for (const [k, v] of Object.entries({ x, y, width: size, height: size, class: 'pg-tabler' })) node.setAttribute(k, String(v));
    parent.append(document.importNode(node, true));
  };

  const kinds: Kind[] = [
    { id: 'canvas', icon: 'artboard', name: tr({ en: 'Canvas', zh: '画板' }), says: tr({ en: 'Screens and flows, side by side', zh: '界面与流程，并排摆开' }), ask: tr({ en: 'Mock up our onboarding screens', zh: '画一套新手引导界面' }) },
    { id: 'slides', icon: 'presentation', name: tr({ en: 'Slides', zh: '幻灯片' }), says: tr({ en: 'Decks you present full screen', zh: '可以全屏放映的演示' }), ask: tr({ en: 'Turn the Q4 plan into a deck', zh: '把 Q4 计划做成幻灯片' }) },
    { id: 'system', icon: 'components', name: tr({ en: 'Design system', zh: '设计系统' }), says: tr({ en: 'Colours, type and components to reuse', zh: '颜色、字体、组件，处处复用' }), ask: tr({ en: 'Set up our colours and buttons', zh: '整理我们的品牌色和按钮' }) },
    { id: 'dashboard', icon: 'chart-histogram', name: tr({ en: 'Dashboard', zh: '仪表盘' }), says: tr({ en: 'Charts and numbers from your data', zh: '直接来自数据的图表和数字' }), ask: tr({ en: 'Chart this quarter’s revenue', zh: '把本季度营收做成图表' }) },
    { id: 'doc', icon: 'file-text', name: tr({ en: 'Doc', zh: '文档' }), says: tr({ en: 'Writing, with comments', zh: '能写能批注的文档' }), ask: tr({ en: 'Draft the launch plan', zh: '起草一份发布计划' }) },
    { id: 'motion', icon: 'movie', name: tr({ en: 'Motion', zh: '动效' }), says: tr({ en: 'Promo videos and animated graphics', zh: '宣传视频与动态图形' }), ask: tr({ en: 'Make a 15-second promo', zh: '做一个 15 秒宣传片' }) },
  ];
  const at = (i: number) => 55 + i * 90;

  // The request, typed into a prompt bar.
  el('rect', { x: 40, y: 4, width: 480, height: 50, rx: 25, class: 'pg-tile td-prompt' });
  icon('user', 22, svg, 60, 18);
  const ask = el('text', { x: 94, y: 35, class: 'td-ask' });
  const words = el('tspan', {}, ask);
  const caret = el('tspan', { class: 'td-caret' }, ask);
  caret.textContent = '|';
  el('circle', { cx: 495, cy: 29, r: 17, class: 'td-send-dot' });
  el('path', { d: 'M495 37 L495 22 M488 29 L495 22 L502 29', class: 'td-send' });

  const routes: Point[][] = kinds.map((_, i) => [[280, 54], [280, 70], [at(i), 70], [at(i), TILE_Y]]);
  const lines = routes.map((pts) => el('polyline', { points: pts.map((p) => p.join(',')).join(' '), class: 'pg-edge' }));
  const packet = el('circle', { r: 5, class: 'pg-packet', opacity: 0 });

  let still = false;
  const bodies = kinds.map((k, i) => {
    const g = el('g', { transform: `translate(${at(i)} ${TILE_Y})`, class: 'pg-node td-kind' });
    const body = el('g', { class: 'pg-node-body' }, g);
    el('rect', { x: -23, y: -23, width: 46, height: 46, rx: 12, class: 'pg-tile' }, body);
    icon(k.icon, 23, body);
    // Long names break into two lines so neighbours don't collide.
    const label = el('text', { y: 41, class: 'td-label' }, g);
    k.name.split(' ').forEach((part, line) => { el('tspan', { x: 0, dy: line ? 15 : 0 }, label).textContent = part; });
    g.addEventListener('click', () => jump(i));
    return body;
  });

  // The sample card: rebuilt for each kind, so its motion starts from the top.
  const stage = el('g', {});
  const show = (i: number): void => {
    bodies.forEach((body, j) => body.classList.toggle('on', j === i));
    const k = kinds[i];
    const card = el('g', { class: 'td-card', style: `transform-origin:${at(i)}px ${CARD.y}px` });
    el('rect', { x: CARD.x, y: CARD.y, width: CARD.w, height: CARD.h, rx: 18, class: 'td-card-bg' }, card);
    el('text', { x: CARD.x + 20, y: CARD.y + 38, class: 'td-title' }, card).textContent = k.name;
    el('text', { x: CARD.x + 20, y: CARD.y + 62, class: 'td-says' }, card).textContent = k.says;
    drawSample(k.id, el('g', { transform: `translate(${CARD.x + 20} ${CARD.y + 80})` }, card));
    stage.replaceChildren(card);
  };
  const type = (i: number, part: number): void => {
    words.textContent = kinds[i].ask.slice(0, Math.round(kinds[i].ask.length * part));
  };

  // The first sample is up at once; the story goes on from there.
  type(0, 1);
  show(0);
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    caret.remove();
    still = true;
    return;
  }

  let elapsed = TYPE_MS + TRAVEL_MS;
  let last = 0;
  let shown = 0;
  let raf = 0;
  let visible = true;
  let live: SVGPolylineElement | undefined;
  const light = (line?: SVGPolylineElement): void => {
    live?.classList.remove('live');
    line?.classList.add('live');
    live = line;
  };

  const frame = (now: number): void => {
    elapsed += Math.max(0, now - last); // a frame can be stamped before run()
    last = now;
    const change = Math.floor(elapsed / CHANGE_MS);
    if (change >= kinds.length * ROUNDS) {
      // Rest after a few rounds, the last sample left up; a click plays again.
      raf = 0;
      svg.classList.add('is-idle');
      return;
    }
    const i = change % kinds.length;
    const t = elapsed - change * CHANGE_MS;
    type(i, Math.min(1, t / TYPE_MS));
    const k = (t - TYPE_MS) / TRAVEL_MS;
    if (k >= 0 && k < 1) {
      light(lines[i]);
      const [x, y] = along(routes[i], ease(k));
      packet.setAttribute('cx', String(x));
      packet.setAttribute('cy', String(y));
      packet.setAttribute('opacity', '1');
    } else packet.setAttribute('opacity', '0');
    if (k >= 1 && shown !== change) {
      shown = change;
      light(lines[i]);
      show(i);
    }
    raf = requestAnimationFrame(frame);
  };

  const run = (): void => {
    if (raf || !visible || document.hidden || svg.classList.contains('is-idle')) return;
    last = performance.now();
    raf = requestAnimationFrame(frame);
  };
  const stop = (): void => {
    cancelAnimationFrame(raf);
    raf = 0;
  };
  /** Plays on from the moment `i`'s sample pops up. */
  function jump(i: number): void {
    if (still) {
      type(i, 1);
      show(i);
      return;
    }
    stop();
    elapsed = i * CHANGE_MS + TYPE_MS + TRAVEL_MS;
    shown = i;
    type(i, 1);
    light(lines[i]);
    packet.setAttribute('opacity', '0');
    show(i);
    svg.classList.remove('is-idle');
    run();
  }
  new IntersectionObserver(([e]) => {
    visible = e.isIntersecting;
    if (visible) run();
    else stop();
  }).observe(svg);
  document.addEventListener('visibilitychange', () => (document.hidden ? stop() : run()));
}
