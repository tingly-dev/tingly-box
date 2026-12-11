// The Tingly Projects hero: an abstract graph of how the parts work together.
// Top to bottom (./layout): you, the IM bots you chat through, the coordinator
// (Tingly Box), the matrix of threads it runs, and the resources they use
// (GitHub, knowledge, a sandbox, the file system). Every line runs down or
// across on shared buses. Messages travel along them step by step (the story
// is in ./beats). Threads come and go: one appears when the coordinator's
// message reaches it, turns while it works, and once its work lands on GitHub
// it is ticked off and leaves. Between the story's messages, working threads
// flash output down to the resources at random, and a thin bar under each
// resource fills as it accumulates.
// The graph has no words; the hero copy beside it says what it shows.
// Reduced motion: a still graph, the matrix at work, the bars part filled.
import { byName, localName, AGENTS, CHANNELS } from '../data/brands';
import { tr } from '../ui/i18n';
import { iconSvg } from '../ui/icons';
import { PLACES, along, route } from './layout';
import { BOTS, RESOURCES, STATIC_EDGES, THREADS, at, edges, isThread, lives, roundMs, timeline, type BotId, type Life, type NodeId, type ResourceId } from './beats';

const NS = 'http://www.w3.org/2000/svg';
const ease = (t: number): number => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);
const ROUNDS = 3;

interface NodeSpec { x: number; y: number; size: number; label: () => string; draw: (g: SVGGElement, size: number) => void }

export function startProjectsGraph(svg: SVGSVGElement): void {
  const el = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, parent: Element = svg): SVGElementTagNameMap[K] => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
    parent.append(n);
    return n;
  };
  const tile = (g: SVGGElement, size: number, cls = 'pg-tile'): void => {
    el('rect', { x: -size / 2, y: -size / 2, width: size, height: size, rx: size * 0.26, class: cls }, g);
  };
  const tabler = (name: string) => (g: SVGGElement, size: number): void => {
    tile(g, size);
    const icon = new DOMParser().parseFromString(iconSvg(name), 'image/svg+xml').documentElement;
    const s = size * 0.5;
    for (const [k, v] of Object.entries({ x: -s / 2, y: -s / 2, width: s, height: s, class: 'pg-tabler' })) icon.setAttribute(k, String(v));
    g.append(document.importNode(icon, true));
  };
  const logo = (src: string) => (g: SVGGElement, size: number): void => {
    tile(g, size);
    const s = size * 0.56;
    el('image', { href: src, x: -s / 2, y: -s / 2, width: s, height: s }, g);
  };
  /** A thread: Claude Code's tile inside a ring that turns while it works and closes with a tick when done. */
  const thread = (g: SVGGElement, size: number): void => {
    el('circle', { r: size / 2 + 9, class: 'pg-ring' }, g);
    logo(byName(AGENTS, 'Claude Code').icon)(g, size);
    const done = el('g', { class: 'pg-done', transform: `translate(${size / 2 - 2} ${-size / 2 + 2})` }, g);
    el('circle', { r: 9, class: 'pg-done-dot' }, done);
    el('path', { d: 'M-4 0.5 L-1.2 3.2 L4 -2.6', class: 'pg-done-tick' }, done);
  };
  const bot = (name: string): NodeSpec['draw'] => logo(byName(CHANNELS, name).icon);
  const threadLabel = () => '';

  // Rows, top to bottom: you · bots · the coordinator · the thread matrix · resources (./layout).
  const BOT_NAMES: Record<BotId, string> = { tg: 'Telegram', lark: 'Feishu / Lark', wx: 'Weixin', ding: 'DingTalk' };
  const RES: Record<ResourceId, [string, () => string]> = {
    gh: ['brand-github', () => 'GitHub'],
    know: ['books', () => tr({ en: 'Knowledge', zh: '知识库' })],
    sandbox: ['container', () => tr({ en: 'Sandbox', zh: '沙箱' })],
    fs: ['folders', () => tr({ en: 'File system', zh: '文件系统' })],
  };
  const NODES = {
    you: { ...PLACES.you, label: () => tr({ en: 'You', zh: '你' }), draw: tabler('user') },
    coord: {
      ...PLACES.coord, label: () => 'Tingly Box',
      draw: (g: SVGGElement, size: number) => {
        tile(g, size, 'pg-tile pg-brand');
        // Centred on the tile: middle anchor, central baseline, size from the tile.
        el('text', { x: 0, y: 0, class: 'pg-brand-t', 'text-anchor': 'middle', 'dominant-baseline': 'central', 'font-size': size * 0.5 }, g).textContent = 'T';
      },
    },
    ...Object.fromEntries(BOTS.map((b) => [b, {
      ...PLACES[b],
      label: () => (b === 'lark' ? tr({ en: 'Lark', zh: '飞书' }) : localName(BOT_NAMES[b])),
      draw: bot(BOT_NAMES[b]),
    }])),
    ...Object.fromEntries(THREADS.map((t) => [t, {
      ...PLACES[t], label: threadLabel, draw: thread,
    }])),
    ...Object.fromEntries(RESOURCES.map((r) => [r, {
      ...PLACES[r], label: RES[r][1], draw: tabler(RES[r][0]),
    }])),
  } as Record<NodeId, NodeSpec>;
  const statics = new Set(STATIC_EDGES.map(([a, b]) => [a, b].sort().join('|')));

  // edges under the nodes; an edge to a thread shows only while the thread is there
  const edgeEls = new Map<string, SVGPolylineElement>();
  const key = (a: NodeId, b: NodeId) => [a, b].sort().join('|');
  const edgeLayer = el('g', {});
  for (const [a, b] of edges()) {
    // Static: you ⇄ bots ⇄ coordinator. Coordinator ⇄ thread: shown while the thread is there. Others only while a message is on them.
    const kind = statics.has(key(a, b)) ? '' : (a === 'coord' && isThread(b)) || (b === 'coord' && isThread(a)) ? ' pg-edge-thread' : ' pg-edge-dyn';
    const line = el('polyline', { points: route(a, b).map((pt) => pt.join(',')).join(' '), class: `pg-edge${kind}` }, edgeLayer);
    line.dataset.a = a;
    line.dataset.b = b;
    edgeEls.set(key(a, b), line);
  }
  // the matrix's empty slots, so its shape reads while threads come and go
  const slotLayer = el('g', {});
  for (const t of THREADS) {
    const n = NODES[t];
    el('rect', { x: n.x - n.size / 2, y: n.y - n.size / 2, width: n.size, height: n.size, rx: n.size * 0.26, class: 'pg-slot' }, slotLayer);
  }
  const packetLayer = el('g', {});
  const bodies = new Map<NodeId, SVGGElement>();
  const nodes = new Map<NodeId, SVGGElement>();
  for (const [id, n] of Object.entries(NODES) as Array<[NodeId, NodeSpec]>) {
    const g = el('g', { transform: `translate(${n.x} ${n.y})`, class: `pg-node${isThread(id) ? ' pg-thread' : ''}` });
    const body = el('g', { class: 'pg-node-body' }, g);
    n.draw(body, n.size);
    // No words in the graph: the icons and their motion say it. The label is the tile's tooltip and nothing more.
    el('title', {}, g).textContent = n.label();
    bodies.set(id, body);
    nodes.set(id, g);
  }
  // Under each resource, a thin bar that fills as the threads' output flows in: what the work accumulates.
  const levels = new Map<ResourceId, { bar: SVGRectElement; count: number; size: number }>();
  for (const r of RESOURCES) {
    const n = NODES[r];
    el('rect', { x: n.x - n.size / 2, y: n.y + n.size / 2 + 8, width: n.size, height: 3, rx: 1.5, class: 'pg-level-track' });
    const bar = el('rect', { x: n.x - n.size / 2, y: n.y + n.size / 2 + 8, width: 0, height: 3, rx: 1.5, class: 'pg-level' });
    levels.set(r, { bar, count: 0, size: n.size });
  }
  const FULL_AFTER = 16;
  const setLevel = (r: ResourceId, count: number): void => {
    const l = levels.get(r)!;
    l.count = count;
    l.bar.setAttribute('width', String(l.size * Math.min(1, count / FULL_AFTER)));
  };

  let alive: Record<string, Life> = {};
  const setLives = (state: Record<string, Life>): void => {
    alive = state;
    for (const t of THREADS) nodes.get(t)!.dataset.life = state[t];
    const shown = (id: string) => !isThread(id as NodeId) || state[id] === 'running' || state[id] === 'done';
    for (const e of edgeEls.values()) e.classList.toggle('gone', !(shown(e.dataset.a!) && shown(e.dataset.b!)));
  };
  // Still (reduced motion, or resting): a matrix at work, a few slots free.
  const allAtWork: Record<string, Life> = Object.fromEntries(THREADS.map((t, i) => [t, i % 4 === 3 ? 'absent' : 'running']));



  // Still: every thread at work, the resources part filled.
  setLives(allAtWork);
  RESOURCES.forEach((r, i) => setLevel(r, [10, 7, 9, 6][i] ?? 8));
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  svg.classList.add('is-playing');

  const steps = timeline();
  const packets: SVGCircleElement[] = [];
  let shownIndex = -2;
  let arrived = false;
  let start = performance.now();
  let raf = 0;
  let resting = false;

  // Between the story's messages, working threads keep sending small flashes of
  // output down to the resources at random: information flowing in and piling up.
  interface Flow { line: SVGPolylineElement; dot: SVGCircleElement; pts: ReturnType<typeof route>; born: number; to: ResourceId }
  const flows: Flow[] = [];
  const flowLayer = el('g', {});
  svg.insertBefore(flowLayer, packetLayer);
  let nextFlow = 0;
  const FLOW_MS = 620;
  const pick = <T,>(list: readonly T[]): T => list[Math.floor(Math.random() * list.length)];
  const clearFlows = (): void => {
    for (const f of flows) { f.line.remove(); f.dot.remove(); }
    flows.length = 0;
  };
  const tickFlows = (t: number): void => {
    if (t >= nextFlow) {
      nextFlow = t + 220 + Math.random() * 420;
      const working = THREADS.filter((th) => alive[th] === 'running');
      if (working.length) {
        const from = pick(working);
        const to = pick(RESOURCES);
        const pts = route(from, to);
        const line = el('polyline', { points: pts.map((pt) => pt.join(',')).join(' '), class: 'pg-flash' }, flowLayer);
        const dot = el('circle', { r: 3, class: 'pg-packet pg-packet-small' }, flowLayer);
        flows.push({ line, dot, pts, born: t, to });
      }
    }
    for (let i = flows.length - 1; i >= 0; i--) {
      const f = flows[i];
      const k = (t - f.born) / FLOW_MS;
      if (k >= 1) {
        f.line.remove();
        f.dot.remove();
        flows.splice(i, 1);
        setLevel(f.to, levels.get(f.to)!.count + 1);
        continue;
      }
      const [x, y] = along(f.pts, ease(k));
      f.dot.setAttribute('cx', String(x));
      f.dot.setAttribute('cy', String(y));
    }
  };

  const frame = (now: number): void => {
    const t = now - start;
    if (t >= roundMs() * ROUNDS) {
      resting = true;
      svg.classList.add('is-idle');
      for (const p of packets) p.remove();
      packets.length = 0;
      for (const e of edgeEls.values()) e.classList.remove('live');
      clearFlows();
      setLives(allAtWork);
      return;
    }
    const { index, progress } = at(t);
    if (index !== shownIndex) {
      // A new round starts with empty resources.
      if (index === 0) {
        clearFlows();
        nextFlow = t;
        for (const r of RESOURCES) setLevel(r, 0);
      }
      shownIndex = index;
      arrived = false;
      for (const p of packets) p.remove();
      packets.length = 0;
      for (const e of edgeEls.values()) e.classList.remove('live');
      // The threads as they were before this step's messages arrive; resting at the end of a round: all gone.
      setLives(lives(index < 0 ? steps.length : index - 1));
      if (index >= 0) {
        for (const [a, b] of steps[index].step) {
          edgeEls.get(key(a, b))?.classList.remove('gone');
          edgeEls.get(key(a, b))?.classList.add('live');
          const p = el('circle', { r: 5, class: 'pg-packet' }, packetLayer);
          p.dataset.from = a;
          p.dataset.to = b;
          packets.push(p);
        }
      }
    }
    if (index >= 0) {
      const k = ease(progress);
      for (const p of packets) {
        const [x, y] = along(route(p.dataset.from as NodeId, p.dataset.to as NodeId), k);
        p.setAttribute('cx', String(x));
        p.setAttribute('cy', String(y));
        p.style.opacity = progress >= 1 ? '0' : '1';
      }
      if (progress >= 1 && !arrived) {
        arrived = true;
        // Arrivals start and finish threads, and the nodes reached give a small pulse.
        setLives(lives(index));
        for (const p of packets) {
          const target = bodies.get(p.dataset.to as NodeId);
          target?.classList.remove('hit');
          void target?.getBoundingClientRect();
          target?.classList.add('hit');
        }
      }
    }
    tickFlows(t);
    raf = requestAnimationFrame(frame);
  };

  const play = (): void => {
    cancelAnimationFrame(raf);
    resting = false;
    shownIndex = -2;
    svg.classList.remove('is-idle');
    start = performance.now();
    raf = requestAnimationFrame(frame);
  };
  // Off screen or in a background tab: stop; on return, carry on where it was.
  let pausedAt = 0;
  const pause = (): void => {
    if (!raf || resting) return;
    cancelAnimationFrame(raf);
    raf = 0;
    pausedAt = performance.now();
  };
  const resume = (): void => {
    if (raf || resting) return;
    start += performance.now() - pausedAt;
    raf = requestAnimationFrame(frame);
  };
  new IntersectionObserver(([e]) => (e.isIntersecting ? resume() : pause())).observe(svg);
  document.addEventListener('visibilitychange', () => (document.visibilityState === 'visible' ? resume() : pause()));
  svg.addEventListener('click', () => {
    if (resting) play();
  });
  play();
}
