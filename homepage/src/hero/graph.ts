// The Tingly Projects hero: an abstract graph of how the parts work together.
// Nodes are icon tiles (you, the coordinator, threads, knowledge, files, the
// IM bots, pull requests); messages travel along the edges between them as
// small packets, one step at a time, telling the story in beats: a goal goes
// in, threads fan out, they read and write knowledge and files, a decision
// travels to you over IM and back, results land as pull requests, and the
// coordinator reports and remembers. The caption under the hero copy follows
// the beat (`<li data-beat="n">` in the page's hidden caption list).
// Reduced motion: the graph stands still, every edge drawn faintly.
import { byName, AGENTS, CHANNELS } from '../data/brands';
import { tr } from '../ui/i18n';
import { iconSvg } from '../ui/icons';
import { at, edges, roundMs, timeline, type NodeId } from './beats';

const NS = 'http://www.w3.org/2000/svg';
const ease = (t: number): number => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);

interface NodeSpec { x: number; y: number; size: number; label: () => string; draw: (g: SVGGElement, size: number) => void }

export function startProjectsGraph(svg: SVGSVGElement, caption: HTMLElement | null, captions: HTMLElement | null): void {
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
  const claude = byName(AGENTS, 'Claude Code').icon;
  const im = ['Telegram', 'Feishu / Lark', 'Weixin'].map((n) => byName(CHANNELS, n).icon);

  const NODES: Record<NodeId, NodeSpec> = {
    you: { x: 50, y: 250, size: 56, label: () => tr({ en: 'You', zh: '你' }), draw: tabler('user') },
    coord: {
      x: 260, y: 250, size: 92, label: () => tr({ en: 'Coordinator', zh: '协调者' }),
      draw: (g, size) => {
        tile(g, size, 'pg-tile pg-brand');
        el('text', { x: 0, y: size * 0.17, class: 'pg-brand-t', 'text-anchor': 'middle' }, g).textContent = 'T';
      },
    },
    t1: { x: 440, y: 110, size: 56, label: () => tr({ en: 'Thread', zh: '线程' }), draw: logo(claude) },
    t2: { x: 440, y: 250, size: 56, label: () => tr({ en: 'Thread', zh: '线程' }), draw: logo(claude) },
    t3: { x: 440, y: 390, size: 56, label: () => tr({ en: 'Thread', zh: '线程' }), draw: logo(claude) },
    know: { x: 260, y: 460, size: 56, label: () => tr({ en: 'Knowledge', zh: '知识库' }), draw: tabler('books') },
    files: { x: 610, y: 350, size: 56, label: () => tr({ en: 'Files', zh: '文件' }), draw: tabler('files') },
    im: {
      x: 160, y: 80, size: 64, label: () => tr({ en: 'IM bots', zh: 'IM 机器人' }),
      draw: (g, size) => {
        tile(g, size);
        const s = size * 0.3;
        im.forEach((src, i) => el('image', { href: src, x: -s * 1.55 + i * s * 1.05, y: -s / 2, width: s, height: s }, g));
      },
    },
    pr: { x: 610, y: 170, size: 56, label: () => tr({ en: 'Pull requests', zh: 'PR' }), draw: tabler('git-pull-request') },
  };

  // edges under the nodes
  const edgeEls = new Map<string, SVGLineElement>();
  const key = (a: NodeId, b: NodeId) => [a, b].sort().join('|');
  const edgeLayer = el('g', {});
  for (const [a, b] of edges()) {
    const A = NODES[a];
    const B = NODES[b];
    edgeEls.set(key(a, b), el('line', { x1: A.x, y1: A.y, x2: B.x, y2: B.y, class: 'pg-edge' }, edgeLayer));
  }
  const packetLayer = el('g', {});
  const nodeEls = new Map<NodeId, SVGGElement>();
  for (const [id, n] of Object.entries(NODES) as Array<[NodeId, NodeSpec]>) {
    const g = el('g', { transform: `translate(${n.x} ${n.y})`, class: 'pg-node' });
    const inner = el('g', { class: 'pg-node-body' }, g);
    n.draw(inner, n.size);
    el('text', { x: 0, y: n.size / 2 + 20, class: 'pg-label', 'text-anchor': 'middle' }, g).textContent = n.label();
    nodeEls.set(id, inner);
  }

  const lines = [...(captions?.querySelectorAll<HTMLElement>('li[data-beat]') ?? [])];
  const setCaption = (beat: number): void => {
    const line = lines.find((li) => Number(li.dataset.beat) === beat);
    if (caption && line && caption.textContent !== line.textContent) caption.textContent = line.textContent;
  };

  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  svg.classList.add('is-playing');

  const steps = timeline();
  const packets: SVGCircleElement[] = [];
  let shownIndex = -2;
  let start = performance.now();
  let raf = 0;
  let rounds = 0;
  const ROUNDS = 3;

  const frame = (now: number): void => {
    const t = now - start;
    if (t >= roundMs() * ROUNDS) {
      rounds = ROUNDS;
      svg.classList.add('is-idle');
      caption?.closest('.hero-level')?.classList.add('is-idle');
      for (const p of packets) p.remove();
      packets.length = 0;
      for (const e of edgeEls.values()) e.classList.remove('live');
      return;
    }
    const { index, beat, progress } = at(t);
    setCaption(beat);
    if (index !== shownIndex) {
      shownIndex = index;
      for (const p of packets) p.remove();
      packets.length = 0;
      for (const e of edgeEls.values()) e.classList.remove('live');
      if (index >= 0) {
        for (const [a, b] of steps[index].step) {
          edgeEls.get(key(a, b))?.classList.add('live');
          packets.push(el('circle', { r: 5, class: 'pg-packet', 'data-from': a, 'data-to': b }, packetLayer));
        }
      }
    }
    if (index >= 0) {
      const k = ease(progress);
      for (const p of packets) {
        const A = NODES[p.dataset.from as NodeId];
        const B = NODES[p.dataset.to as NodeId];
        p.setAttribute('cx', String(A.x + (B.x - A.x) * k));
        p.setAttribute('cy', String(A.y + (B.y - A.y) * k));
        p.style.opacity = progress >= 1 ? '0' : '1';
        if (progress >= 1 && !p.dataset.hit) {
          p.dataset.hit = '1';
          const target = nodeEls.get(p.dataset.to as NodeId);
          target?.classList.remove('hit');
          void target?.getBoundingClientRect();
          target?.classList.add('hit');
        }
      }
    }
    raf = requestAnimationFrame(frame);
  };

  const play = (): void => {
    cancelAnimationFrame(raf);
    rounds = 0;
    shownIndex = -2;
    svg.classList.remove('is-idle');
    caption?.closest('.hero-level')?.classList.remove('is-idle');
    start = performance.now();
    raf = requestAnimationFrame(frame);
  };
  // Off screen or in a background tab: stop; on return, carry on where it was.
  let pausedAt = 0;
  const pause = (): void => {
    if (!raf || rounds >= ROUNDS) return;
    cancelAnimationFrame(raf);
    raf = 0;
    pausedAt = performance.now();
  };
  const resume = (): void => {
    if (raf || rounds >= ROUNDS) return;
    start += performance.now() - pausedAt;
    raf = requestAnimationFrame(frame);
  };
  new IntersectionObserver(([e]) => (e.isIntersecting ? resume() : pause())).observe(svg);
  document.addEventListener('visibilitychange', () => (document.visibilityState === 'visible' ? resume() : pause()));
  svg.addEventListener('click', () => {
    if (rounds >= ROUNDS) play();
  });
  play();
}
