// The Projects hero's story (src/hero/graph.ts draws and plays it). Top to
// bottom: you, the chat bots you talk through, the coordinator (Tingly Box),
// a matrix of thread slots, and the resources threads work with. Messages
// travel between nodes step by step. Threads come and go in the matrix: a
// slot fills when the coordinator's message reaches it, the thread works with
// the resources, and once its work lands on GitHub it is done and leaves.
// No imports, so the node tests read it directly.

export type BotId = 'tg' | 'lark' | 'wx' | 'ding';
export type ResourceId = 'gh' | 'know' | 'sandbox' | 'fs';
export type ThreadId = 's1' | 's2' | 's3' | 's4' | 's5' | 's6' | 's7' | 's8';
export type NodeId = 'you' | 'coord' | BotId | ResourceId | ThreadId;
/** One step: messages that travel at the same time. */
export type Step = Array<[NodeId, NodeId]>;
/** One beat: its steps, one after another. */
export type Beat = Step[];

export const BOTS: readonly BotId[] = ['tg', 'lark', 'wx', 'ding'];
export const RESOURCES: readonly ResourceId[] = ['gh', 'know', 'sandbox', 'fs'];
/** The matrix, row by row (two staggered rows of four). */
export const THREADS: readonly ThreadId[] = ['s1', 's2', 's3', 's4', 's5', 's6', 's7', 's8'];
export const isThread = (id: NodeId): id is ThreadId => (THREADS as readonly string[]).includes(id);

/** Always drawn, faintly: you reach the coordinator through every bot. */
export const STATIC_EDGES: Array<[NodeId, NodeId]> = BOTS.flatMap((b): Array<[NodeId, NodeId]> => [['you', b], [b, 'coord']]);

export const BEATS: Beat[] = [
  // 0 — a goal comes in from a chat
  [[['you', 'lark']], [['lark', 'coord']]],
  // 1 — the coordinator starts threads
  [[['coord', 's1'], ['coord', 's5'], ['coord', 's3']]],
  // 2 — more as the work grows; threads use knowledge and the sandbox
  [[['coord', 's7'], ['coord', 's2'], ['s1', 'know'], ['s5', 'sandbox']]],
  // 3 — they test, share files, and the first lands on GitHub
  [[['s3', 'fs'], ['s7', 'sandbox'], ['s1', 'gh']]],
  // 4 — a decision reaches you on another chat app, and your answer goes back
  [[['s5', 'coord']], [['coord', 'tg']], [['tg', 'you']], [['you', 'tg']], [['tg', 'coord']], [['coord', 's5']]],
  // 5 — finished threads leave, new ones fill the matrix
  [[['s3', 'gh'], ['s2', 'know'], ['coord', 's4'], ['coord', 's8']]],
  // 6 — the work keeps flowing
  [[['s7', 'gh'], ['s4', 'fs'], ['s8', 'sandbox'], ['coord', 's6']]],
  // 7 — everything lands, the coordinator reports back and keeps what it learned
  [[['s5', 'gh'], ['s2', 'gh'], ['s4', 'gh'], ['s8', 'gh'], ['s6', 'gh']], [['coord', 'wx'], ['coord', 'know']], [['wx', 'you']]],
];

/** One step's length, in ms: a packet travels for TRAVEL, then the edge rests. */
export const STEP_MS = 1150;
export const TRAVEL_MS = 820;
/** Rest at the end of a round before the next one. */
export const REST_MS = 1800;

/** The steps of a round, flattened, with the beat each belongs to. */
export function timeline(beats: Beat[] = BEATS): Array<{ beat: number; step: Step }> {
  return beats.flatMap((b, beat) => b.map((step) => ({ beat, step })));
}

/** A round's length in ms. */
export function roundMs(beats: Beat[] = BEATS): number {
  return timeline(beats).length * STEP_MS + REST_MS;
}

/** Where a round is at `t` ms: the step index (or -1 resting), and how far its packets have travelled (0..1). */
export function at(t: number, beats: Beat[] = BEATS): { index: number; beat: number; progress: number } {
  const steps = timeline(beats);
  const local = ((t % roundMs(beats)) + roundMs(beats)) % roundMs(beats);
  const index = Math.floor(local / STEP_MS);
  if (index >= steps.length) return { index: -1, beat: beats.length - 1, progress: 1 };
  return { index, beat: steps[index].beat, progress: Math.min(1, (local - index * STEP_MS) / TRAVEL_MS) };
}

/** Every pair of nodes some step or the static set connects, once. */
export function edges(beats: Beat[] = BEATS): Array<[NodeId, NodeId]> {
  const seen = new Map<string, [NodeId, NodeId]>();
  for (const [a, b] of [...STATIC_EDGES, ...timeline(beats).flatMap(({ step }) => step)]) {
    const key = [a, b].sort().join('|');
    if (!seen.has(key)) seen.set(key, [a, b]);
  }
  return [...seen.values()];
}

/** A thread's life: not there yet, running, finished (its work landed), gone. */
export type Life = 'absent' | 'running' | 'done' | 'gone';

/**
 * The threads' lives once the messages of steps 0..`index` have arrived
 * (`index` -1: before the round; past the last step: resting). A message
 * reaching a thread starts it; a thread's message reaching GitHub finishes it;
 * a thread finished in an earlier step is gone.
 */
export function lives(index: number, beats: Beat[] = BEATS): Record<ThreadId, Life> {
  const out = Object.fromEntries(THREADS.map((t) => [t, 'absent'])) as Record<ThreadId, Life>;
  const steps = timeline(beats);
  for (let i = 0; i <= index && i < steps.length; i++) {
    for (const t of THREADS) if (out[t] === 'done') out[t] = 'gone';
    for (const [a, b] of steps[i].step) {
      if (isThread(b) && out[b] === 'absent') out[b] = 'running';
      if (isThread(a) && b === 'gh') out[a] = 'done';
    }
  }
  if (index >= steps.length) for (const t of THREADS) if (out[t] === 'done') out[t] = 'gone';
  return out;
}
