// Where the Projects hero's nodes sit and how its edges run (src/hero/graph.ts
// draws them). Top to bottom: you · the bots · Tingly Box · the thread matrix
// (two rows of four, the second staggered under the gaps of the first) ·
// the resources. Edges run like an org chart so none crosses a tile:
//   - you ⇄ bot: down to a short bus under you, across, down into the bot;
//   - bot ⇄ Tingly Box: down to a bus under the bots, across, down into Tingly Box;
//   - Tingly Box ⇄ thread: down to a bus under Tingly Box, across, down into the
//     thread (drops to the second row fall through the first row's gaps);
//   - thread ⇄ resource: down to a bus under the matrix, across, down (drops
//     from the first row fall through the second row's gaps);
//   - Tingly Box ⇄ resource: out to the side, round the matrix, in from below.
// No imports beyond the story's types, so the node tests read it directly.
import { BOTS, RESOURCES, THREADS, isThread, type NodeId } from './beats.ts';

export type Point = [number, number];

export const VIEW = { x: 0, y: 0, w: 560, h: 610 };
const CX = VIEW.w / 2;

export interface Place { x: number; y: number; size: number }

const row = (xs: number[], y: number, size: number) => xs.map((x): Place => ({ x, y, size }));
const BOT_ROW = row([100, 220, 340, 460], 128, 42);
const THREAD_ROW_1 = row([70, 190, 310, 430], 350, 42);
const THREAD_ROW_2 = row([130, 250, 370, 490], 432, 42);
const RES_ROW = row([100, 220, 340, 460], 562, 44);

export const PLACES: Record<NodeId, Place> = {
  you: { x: CX, y: 34, size: 46 },
  coord: { x: CX, y: 236, size: 74 },
  ...(Object.fromEntries(BOTS.map((b, i) => [b, BOT_ROW[i]])) as Record<string, Place>),
  ...(Object.fromEntries(THREADS.map((t, i) => [t, (i < 4 ? THREAD_ROW_1 : THREAD_ROW_2)[i % 4]])) as Record<string, Place>),
  ...(Object.fromEntries(RESOURCES.map((r, i) => [r, RES_ROW[i]])) as Record<string, Place>),
} as Record<NodeId, Place>;

/** The bus under you, the bus under the bots, the bus under Tingly Box, the bus under the matrix, and the side lane round the matrix. */
export const BUS_YOU = 82;
export const BUS_BOTS = 178;
export const BUS_TOP = 300;
export const BUS_BOTTOM = 498;
export const SIDE = VIEW.w - 14;

const isBot = (id: NodeId) => (BOTS as readonly string[]).includes(id);
const isResource = (id: NodeId) => (RESOURCES as readonly string[]).includes(id);
const at = (id: NodeId): Point => [PLACES[id].x, PLACES[id].y];

/** The route a message takes from `a` to `b`, as a polyline from centre to centre. */
export function route(a: NodeId, b: NodeId): Point[] {
  // Every route is stored one way round (downwards); the other way is its reverse.
  const down = (from: NodeId, to: NodeId): Point[] | null => {
    const [ax, ay] = at(from);
    const [bx, by] = at(to);
    if (from === 'you' && isBot(to)) return [[ax, ay], [ax, BUS_YOU], [bx, BUS_YOU], [bx, by]];
    if (isBot(from) && to === 'coord') return [[ax, ay], [ax, BUS_BOTS], [bx, BUS_BOTS], [bx, by]];
    if (from === 'coord' && isThread(to)) return [[ax, ay], [ax, BUS_TOP], [bx, BUS_TOP], [bx, by]];
    if (isThread(from) && isResource(to)) return [[ax, ay], [ax, BUS_BOTTOM], [bx, BUS_BOTTOM], [bx, by]];
    if (from === 'coord' && isResource(to)) return [[ax, ay], [SIDE, ay], [SIDE, BUS_BOTTOM], [bx, BUS_BOTTOM], [bx, by]];
    if (ay < by) return [[ax, ay], [bx, by]];
    return null;
  };
  const forward = down(a, b);
  if (forward) return forward;
  const back = down(b, a);
  if (back) return [...back].reverse();
  return [at(a), at(b)];
}

/** Total length of a polyline. */
export function length(points: Point[]): number {
  let n = 0;
  for (let i = 1; i < points.length; i++) n += Math.hypot(points[i][0] - points[i - 1][0], points[i][1] - points[i - 1][1]);
  return n;
}

/** The point a fraction `t` (0..1) of the way along a polyline. */
export function along(points: Point[], t: number): Point {
  let left = Math.max(0, Math.min(1, t)) * length(points);
  for (let i = 1; i < points.length; i++) {
    const [x0, y0] = points[i - 1];
    const [x1, y1] = points[i];
    const seg = Math.hypot(x1 - x0, y1 - y0);
    if (left <= seg || i === points.length - 1) {
      const k = seg === 0 ? 0 : Math.min(1, left / seg);
      return [x0 + (x1 - x0) * k, y0 + (y1 - y0) * k];
    }
    left -= seg;
  }
  return points[points.length - 1];
}
