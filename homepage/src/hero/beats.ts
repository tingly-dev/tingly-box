// The Projects hero's story (src/hero/graph.ts draws and plays it): which
// messages travel between which nodes, step by step. No imports, so the node
// tests read it directly.
export type NodeId = 'you' | 'coord' | 't1' | 't2' | 't3' | 'know' | 'files' | 'im' | 'pr';
/** One step: messages that travel at the same time. */
export type Step = Array<[NodeId, NodeId]>;
/** One beat: its steps, one after another. */
export type Beat = Step[];

export const BEATS: Beat[] = [
  // 0 — a goal goes to the coordinator
  [[['you', 'coord']]],
  // 1 — it fans out into threads
  [[['coord', 't1'], ['coord', 't2'], ['coord', 't3']]],
  // 2 — threads draw on knowledge and pass files along
  [[['know', 't3']], [['t3', 'files']], [['files', 't2']]],
  // 3 — a decision reaches you, wherever you are, and your answer goes back
  [[['t2', 'coord']], [['coord', 'im']], [['im', 'you']], [['you', 'im']], [['im', 'coord']], [['coord', 't2']]],
  // 4 — results land as pull requests
  [[['t1', 'pr'], ['t2', 'pr']]],
  // 5 — the coordinator hears back, reports and remembers
  [[['t1', 'coord'], ['t2', 'coord']], [['coord', 'im'], ['coord', 'know']], [['im', 'you']]],
];

/** One step's length, in ms: a packet travels for TRAVEL, then the edge rests. */
export const STEP_MS = 1100;
export const TRAVEL_MS = 800;
/** Rest at the end of a round before the next one. */
export const REST_MS = 1600;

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

/** Every pair of nodes some step connects, once (the drawn edges). */
export function edges(beats: Beat[] = BEATS): Array<[NodeId, NodeId]> {
  const seen = new Map<string, [NodeId, NodeId]>();
  for (const { step } of timeline(beats)) {
    for (const [a, b] of step) {
      const key = [a, b].sort().join('|');
      if (!seen.has(key)) seen.set(key, [a, b]);
    }
  }
  return [...seen.values()];
}

