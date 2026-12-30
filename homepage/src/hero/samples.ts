// The samples the Design hero (./design) pops up: one moving example per kind,
// drawn in a 500 × 300 box with real-looking words and figures, so a visitor
// sees at a glance what the kind makes. Colour belongs to the artwork only.
// The motion is CSS (`.td-*` in styles.css) and every element's own attributes
// are its finished state, so with animations off each sample is a still picture.
import { tr } from '../ui/i18n';

const NS = 'http://www.w3.org/2000/svg';

export type SampleKind = 'canvas' | 'slides' | 'system' | 'dashboard' | 'doc' | 'motion';

export function drawSample(kind: SampleKind, parent: SVGGElement): void {
  const el = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, into: Element = parent): SVGElementTagNameMap[K] => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
    into.append(n);
    return n;
  };
  const anim = <T extends SVGElement>(n: T, name: string, delay = 0): T => {
    n.classList.add(name);
    n.style.animationDelay = `${delay}ms`;
    return n;
  };
  const group = (name: string, delay = 0, into: Element = parent): SVGGElement => anim(el('g', {}, into), name, delay);
  /** A block; `tone` is one of the `.td-*` fills. */
  const box = (x: number, y: number, w: number, h: number, tone: string, into: Element = parent, rx = 6): SVGRectElement =>
    el('rect', { x, y, width: w, height: h, rx, class: `td-${tone}` }, into);
  const text = (x: number, y: number, words: string, cls: string, into: Element = parent): SVGTextElement => {
    const n = el('text', { x, y, class: cls }, into);
    n.textContent = words;
    return n;
  };
  const cursor = (x: number, y: number, into: Element): void => {
    el('path', { d: `M${x} ${y} l0 28 l7 -7 l6 13 l7 -3 l-6 -12 l10 0 z`, class: 'td-cursor' }, into);
  };

  const draw: Record<SampleKind, () => void> = {
    // Three screens on a board; the middle one is picked up and put in place.
    canvas: () => {
      box(0, 0, 500, 300, 'board', parent, 12);
      const screen = (x: number, y: number, tone: string, title: string, into: Element): void => {
        box(x, y, 136, 232, 'sheet', into, 14);
        box(x + 14, y + 16, 46, 7, tone, into, 3);
        text(x + 14, y + 48, title, 'td-h3', into);
        box(x + 14, y + 62, 108, 74, `${tone}-soft`, into, 8);
        el('circle', { cx: x + 68, cy: y + 99, r: 18, class: `td-${tone}` }, into);
        box(x + 14, y + 150, 108, 7, 'line', into, 3);
        box(x + 14, y + 165, 82, 7, 'line', into, 3);
        box(x + 14, y + 190, 108, 28, tone, into, 14);
        text(x + 68, y + 209, tr({ en: 'Continue', zh: '继续' }), 'td-button', into);
      };
      screen(22, 40, 'blue', tr({ en: 'Welcome', zh: '欢迎' }), group('td-pop', 100));
      screen(342, 40, 'green', tr({ en: 'All set', zh: '完成' }), group('td-pop', 400));
      const moved = group('td-drag', 250);
      screen(182, 28, 'orange', tr({ en: 'Your team', zh: '你的团队' }), moved);
      el('rect', { x: 177, y: 23, width: 146, height: 242, rx: 18, class: 'td-select' }, moved);
      cursor(286, 186, moved);
    },
    // A deck: the cover leaves and the next slide comes in.
    slides: () => {
      box(0, 0, 500, 300, 'board', parent, 12);
      [0, 1, 2, 3].forEach((i) => box(14, 18 + i * 68, 76, 52, i === 1 ? 'blue-soft' : 'sheet'));
      anim(el('rect', { x: 10, y: 82, width: 84, height: 60, rx: 9, class: 'td-select-blue' }), 'td-thumbs', 500);
      box(106, 18, 380, 264, 'blue-soft', parent, 10);
      text(134, 72, tr({ en: 'Q4 PLAN', zh: 'Q4 计划' }), 'td-eyebrow');
      text(134, 116, tr({ en: 'Ship the new', zh: '上线全新的' }), 'td-headline');
      text(134, 152, tr({ en: 'onboarding', zh: '新手引导' }), 'td-headline');
      ([['3', tr({ en: 'teams', zh: '个团队' })], ['6', tr({ en: 'weeks', zh: '周' })], ['+18%', tr({ en: 'activation', zh: '激活率' })]] as const).forEach(([n, l], i) => {
        const g = group('td-rise', 1500 + i * 160);
        box(134 + i * 112, 184, 100, 70, 'sheet', g, 8);
        text(148 + i * 112, 220, n, 'td-figure', g);
        text(148 + i * 112, 241, l, 'td-small', g);
      });
      const cover = group('td-leave', 700);
      cover.setAttribute('opacity', '0'); // gone once it has left
      box(106, 18, 380, 264, 'night', cover, 10);
      text(134, 150, tr({ en: 'Q4 Kick-off', zh: 'Q4 启动会' }), 'td-headline td-on-night', cover);
      box(134, 176, 60, 6, 'blue', cover, 3);
    },
    // Colours, type and components; picking a colour recolours them all.
    system: () => {
      box(0, 0, 500, 300, 'sheet', parent, 12);
      ['night', 'blue', 'blue-soft', 'green', 'orange', 'board'].forEach((tone, i) => anim(box(24 + i * 58, 22, 46, 46, tone, parent, 10), 'td-pop', 100 + i * 100));
      anim(el('rect', { x: 193, y: 17, width: 56, height: 56, rx: 14, class: 'td-select' }), 'td-pick', 1300);
      text(24, 146, 'Aa', 'td-aa-serif');
      text(122, 146, 'Aa', 'td-aa-sans');
      text(216, 123, 'Instrument Serif', 'td-small');
      text(216, 144, 'Inter', 'td-small');
      const themed = (n: SVGElement): void => { anim(n, 'td-theme', 1300); };
      themed(box(24, 184, 130, 42, 'green', parent, 10));
      text(89, 211, tr({ en: 'Get started', zh: '立即开始' }), 'td-button');
      box(168, 184, 118, 42, 'sheet', parent, 10);
      text(227, 211, tr({ en: 'Cancel', zh: '取消' }), 'td-button td-on-sheet');
      themed(box(304, 190, 58, 30, 'green', parent, 15));
      el('circle', { cx: 347, cy: 205, r: 11, class: 'td-white' });
      box(24, 246, 262, 34, 'sheet', parent, 8);
      text(38, 268, 'name@company.com', 'td-small');
      themed(box(304, 246, 92, 34, 'green', parent, 17));
      text(350, 268, tr({ en: 'New', zh: '新' }), 'td-button');
    },
    // Figures arrive, bars grow, the trend draws itself.
    dashboard: () => {
      box(0, 0, 500, 300, 'sheet', parent, 12);
      ([[tr({ en: 'Revenue', zh: '营收' }), '$48,360', '+12%'], [tr({ en: 'Active plans', zh: '活跃订阅' }), '2,418', '+8%']] as const).forEach(([l, n, d], i) => {
        const g = group('td-rise', i * 180);
        box(18 + i * 236, 16, 228, 82, 'board', g, 10);
        text(34 + i * 236, 40, l, 'td-small', g);
        text(34 + i * 236, 80, n, 'td-figure-big', g);
        text(230 + i * 236, 80, d, 'td-delta', g);
      });
      [66, 92, 80, 118, 106, 140, 170].forEach((h, i) => anim(box(24 + i * 66, 284 - h, 52, h, i === 6 ? 'blue' : 'blue-pale', parent, 5), 'td-grow', 450 + i * 120));
      anim(el('path', { d: 'M50 206 L116 178 L182 188 L248 150 L314 158 L380 126 L446 110', pathLength: 1, class: 'td-stroke' }), 'td-draw', 1300);
    },
    // Text is written line by line, then someone comments on it.
    doc: () => {
      box(0, 0, 500, 300, 'board', parent, 12);
      box(20, 16, 340, 270, 'sheet', parent, 8);
      anim(text(44, 58, tr({ en: 'Launch plan', zh: '发布计划' }), 'td-headline'), 'td-type', 100);
      const line = (y: number, w: number, delay: number): void => { anim(box(44, y, w, 8, 'line', parent, 4), 'td-write', delay); };
      line(80, 290, 500); line(98, 262, 700); line(116, 180, 900);
      anim(text(44, 156, tr({ en: 'Timeline', zh: '时间表' }), 'td-h3'), 'td-type', 1100);
      anim(box(42, 170, 250, 22, 'yellow', parent, 4), 'td-write', 2000);
      text(50, 186, tr({ en: 'Public beta opens in March', zh: '三月开放公开测试' }), 'td-body');
      line(204, 290, 1300); line(222, 240, 1500); line(240, 272, 1700);
      const note = group('td-pop', 2400);
      box(330, 150, 152, 88, 'yellow', note, 10);
      el('circle', { cx: 350, cy: 172, r: 10, class: 'td-orange' }, note);
      text(368, 177, 'Mia', 'td-strong', note);
      text(342, 204, tr({ en: 'Can we add the', zh: '这里能加上' }), 'td-body', note);
      text(342, 222, tr({ en: 'exact date?', zh: '具体日期吗？' }), 'td-body', note);
    },
    // A promo scene playing, with the playhead running along its timeline.
    motion: () => {
      box(0, 0, 500, 300, 'board', parent, 12);
      box(14, 14, 472, 188, 'night', parent, 10);
      anim(el('circle', { cx: 392, cy: 74, r: 34, class: 'td-orange' }), 'td-bounce');
      anim(box(336, 116, 56, 56, 'blue', parent, 14), 'td-spin');
      anim(text(46, 96, tr({ en: 'Meet Tingly', zh: '认识 Tingly' }), 'td-promo td-on-night'), 'td-slide', 200);
      anim(text(46, 136, tr({ en: 'AI drafts. You decide.', zh: 'AI 起稿，你来定稿' }), 'td-body td-on-night'), 'td-slide', 600);
      anim(el('path', { d: 'M44 34 l0 22 l19 -11 z', class: 'td-white' }), 'td-pop', 100);
      box(14, 212, 472, 74, 'sheet', parent, 8);
      ([[30, 190, 'blue', 224], [140, 240, 'orange', 244], [268, 196, 'green', 264]] as const).forEach(([x, w, tone, y]) => box(x, y, w, 12, tone));
      anim(box(456, 216, 3, 66, 'night', parent, 1.5), 'td-play');
    },
  };
  draw[kind]();
}
