// The Tingly Design hero: the same abstract tiles and messages as the Projects
// hero (./graph). Top to bottom: you · the two ways to edit (your pointer, the
// agent) · the design, which is plain files · the six kinds it can be. A change
// travels down one of the two ways into the files, then out to one kind.
// No words; the hero copy beside it says what it shows.
// Reduced motion: the still graph.
import { byName, AGENTS } from '../data/brands';
import { tr } from '../ui/i18n';
import { iconSvg } from '../ui/icons';
import { along, type Point } from './layout';

const NS = 'http://www.w3.org/2000/svg';
const ease = (t: number): number => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);
const STEP_MS = 1150;
const TRAVEL_MS = 820;
const CHANGES = 12;

interface Node { x: number; y: number; size: number; label: string; icon?: string; logo?: string }

export function startDesignGraph(svg: SVGSVGElement): void {
  const el = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, parent: Element = svg): SVGElementTagNameMap[K] => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
    parent.append(n);
    return n;
  };

  const you: Node = { x: 280, y: 52, size: 50, icon: 'user', label: tr({ en: 'You', zh: '你' }) };
  const ways: Node[] = [
    { x: 160, y: 188, size: 54, icon: 'pointer', label: tr({ en: 'Edit by hand', zh: '手动编辑' }) },
    { x: 400, y: 188, size: 54, logo: byName(AGENTS, 'Claude Code').icon, label: 'Claude Code' },
  ];
  const files: Node = { x: 280, y: 342, size: 82, icon: 'files', label: tr({ en: 'Plain files', zh: '纯文本文件' }) };
  const kinds: Node[] = ([
    ['artboard', tr({ en: 'Canvas', zh: '画板' })],
    ['presentation', tr({ en: 'Slides', zh: '幻灯片' })],
    ['components', tr({ en: 'Design system', zh: '设计系统' })],
    ['chart-histogram', tr({ en: 'Dashboard', zh: '仪表盘' })],
    ['file-text', tr({ en: 'Docs', zh: '文档' })],
    ['movie', tr({ en: 'Motion', zh: '动效' })],
  ]).map(([icon, label], i) => ({ x: 55 + i * 90, y: 520, size: 48, icon, label }));

  // Lines run down or across on shared buses, as in the Projects hero.
  const elbow = (a: Node, b: Node, bus: number): Point[] => [[a.x, a.y], [a.x, bus], [b.x, bus], [b.x, b.y]];
  const toWay = ways.map((w) => elbow(you, w, 118));
  const toFiles = ways.map((w) => elbow(w, files, 262));
  const toKind = kinds.map((k) => elbow(files, k, 442));

  const line = (pts: Point[]) => el('polyline', { points: pts.map((p) => p.join(',')).join(' '), class: 'pg-edge' });
  const lines = { way: toWay.map(line), files: toFiles.map(line), kind: toKind.map(line) };
  const packet = el('circle', { r: 5, class: 'pg-packet', opacity: 0 });

  const node = (n: Node, brand = false): SVGGElement => {
    const g = el('g', { transform: `translate(${n.x} ${n.y})`, class: 'pg-node' });
    const body = el('g', { class: 'pg-node-body' }, g);
    el('rect', { x: -n.size / 2, y: -n.size / 2, width: n.size, height: n.size, rx: n.size * 0.26, class: brand ? 'pg-tile pg-brand' : 'pg-tile' }, body);
    const s = n.size * (n.logo ? 0.56 : 0.5);
    const box = { x: -s / 2, y: -s / 2, width: s, height: s };
    if (n.logo) el('image', { href: n.logo, ...box }, body);
    else {
      const icon = new DOMParser().parseFromString(iconSvg(n.icon!), 'image/svg+xml').documentElement;
      for (const [k, v] of Object.entries({ ...box, class: brand ? 'pg-tabler pg-on-brand' : 'pg-tabler' })) icon.setAttribute(k, String(v));
      body.append(document.importNode(icon, true));
    }
    el('title', {}, g).textContent = n.label;
    return body;
  };
  const youBody = node(you);
  const wayBodies = ways.map((w) => node(w));
  const filesBody = node(files, true);
  const kindBodies = kinds.map((k) => node(k));

  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;

  // One change = three messages: you → a way → the files → a kind.
  const step = (i: number) => {
    const change = Math.floor(i / 3);
    const way = change % 2;
    const kind = change % kinds.length;
    return [
      { pts: toWay[way], line: lines.way[way], to: wayBodies[way] },
      { pts: toFiles[way], line: lines.files[way], to: filesBody },
      { pts: toKind[kind], line: lines.kind[kind], to: kindBodies[kind] },
    ][i % 3];
  };
  const pulse = (body: SVGGElement): void => {
    body.classList.remove('hit');
    void body.getBoundingClientRect();
    body.classList.add('hit');
  };

  let elapsed = 0;
  let last = 0;
  let index = -1;
  let arrived = false;
  let raf = 0;
  let visible = true;

  const frame = (now: number): void => {
    elapsed += Math.max(0, now - last); // a frame can be stamped before run()
    last = now;
    const i = Math.floor(elapsed / STEP_MS);
    if (i >= CHANGES * 3) {
      // Rest after a few changes; a click plays it again.
      raf = 0;
      packet.style.opacity = '0';
      step(index).line.classList.remove('live');
      svg.classList.add('is-idle');
      return;
    }
    if (i !== index) {
      if (index >= 0) step(index).line.classList.remove('live');
      index = i;
      arrived = false;
      step(i).line.classList.add('live');
      if (i % 3 === 0) pulse(youBody);
    }
    const k = Math.min(1, (elapsed - i * STEP_MS) / TRAVEL_MS);
    const [x, y] = along(step(i).pts, ease(k));
    packet.setAttribute('cx', String(x));
    packet.setAttribute('cy', String(y));
    packet.style.opacity = k >= 1 ? '0' : '1';
    if (k >= 1 && !arrived) {
      arrived = true;
      pulse(step(i).to);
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
  new IntersectionObserver(([e]) => {
    visible = e.isIntersecting;
    if (visible) run();
    else stop();
  }).observe(svg);
  document.addEventListener('visibilitychange', () => (document.hidden ? stop() : run()));
  svg.addEventListener('click', () => {
    if (!svg.classList.contains('is-idle')) return;
    svg.classList.remove('is-idle');
    elapsed = 0;
    index = -1;
    run();
  });
  run();
}
